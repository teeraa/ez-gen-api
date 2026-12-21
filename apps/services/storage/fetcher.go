package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ProviderHostSuffixes lists the hosts BytePlus serves generated media from.
// Fetching only from these keeps a tampered provider response from turning the
// server into an open proxy (SSRF).
var ProviderHostSuffixes = []string{"volces.com", "bytepluses.com", "byteplus.com"}

var ErrHostNotAllowed = errors.New("media host not allowed")

// FetchStatusError is a non-200 answer from the media host. Code is the host's own error code
// (TOS answers with an XML or JSON body naming it, e.g. "InvalidArgument"), "" when there is none.
type FetchStatusError struct {
	Host      string
	Status    int
	Code      string
	RequestID string // provider request id (x-tos-request-id); safe to log, useful for support tickets
	Snippet   string // sanitized body excerpt, only set when the host returned no error Code
}

func (e *FetchStatusError) Error() string {
	s := fmt.Sprintf("fetch media from %s: status %d", e.Host, e.Status)
	if e.Code != "" {
		s += fmt.Sprintf(" (%s)", e.Code)
	}
	if e.RequestID != "" {
		s += " request-id=" + e.RequestID
	}
	if e.Snippet != "" {
		s += " body=" + strconv.Quote(e.Snippet)
	}
	return s
}

// Permanent reports a refusal that asking again for the same object cannot change (a bad,
// expired or forbidden link, or an object that is gone); 408 and 429 are worth retrying.
func (e *FetchStatusError) Permanent() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout && e.Status != http.StatusTooManyRequests
}

var providerCodeRe = regexp.MustCompile(`<Code>([A-Za-z0-9._-]{1,64})</Code>|"(?:Code|code)"\s*:\s*"([A-Za-z0-9._-]{1,64})"`)

// providerErrorCode is the error code in a TOS / S3-style error body; never the message, which
// can echo the signed request.
func providerErrorCode(body []byte) string {
	m := providerCodeRe.FindSubmatch(body)
	if m == nil {
		return ""
	}
	if len(m[1]) > 0 {
		return string(m[1])
	}
	return string(m[2])
}

var (
	snippetURLRe = regexp.MustCompile(`https?://[^\s"'<>]+`)
	snippetSigRe = regexp.MustCompile(`(?i)(signature|x-tos-[a-z0-9-]*|credential|security-token|token)=[^\s&"'<>]+`)
)

// sanitizeSnippet reduces a response body to a short one-line excerpt safe for logs. It drops any
// URL or signed query parameter first so a signed media link can never reach the logs, which is why
// it is used only when there is no provider Code to name the failure (e.g. a proxy or CDN error page).
func sanitizeSnippet(body []byte) string {
	s := snippetURLRe.ReplaceAllString(string(body), "<url>")
	s = snippetSigRe.ReplaceAllString(s, "$1=<redacted>")
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 180 {
		s = string(r[:180]) + "…"
	}
	return s
}

// HTTPFetcher downloads provider output into memory. Outputs are short clips,
// so buffering keeps uploads simple and gives Supabase a known Content-Length.
type HTTPFetcher struct {
	http         *http.Client
	hostSuffixes []string
	maxBytes     int64
}

func NewHTTPFetcher(httpClient *http.Client, hostSuffixes []string, maxBytes int64) *HTTPFetcher {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Minute}
	}
	return &HTTPFetcher{http: httpClient, hostSuffixes: hostSuffixes, maxBytes: maxBytes}
}

func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", errors.New("fetch media: invalid url")
	}
	if u.Scheme != "https" || !f.hostAllowed(u.Hostname()) {
		return nil, "", fmt.Errorf("fetch media from %q: %w", u.Hostname(), ErrHostNotAllowed)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("fetch media: %w", err)
	}
	resp, err := f.http.Do(req)
	if err != nil {
		// url.Error embeds the full signed URL; keep only the cause out of the logs.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return nil, "", fmt.Errorf("fetch media from %s: %w", u.Hostname(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		ferr := &FetchStatusError{
			Host:      u.Hostname(),
			Status:    resp.StatusCode,
			Code:      providerErrorCode(body),
			RequestID: resp.Header.Get("X-Tos-Request-Id"),
		}
		// No provider Code means the refusal likely came from something other than the media host
		// itself (a proxy or CDN error page). A sanitized excerpt tells blocked egress apart from a
		// genuine provider refusal without leaking the signed link.
		if ferr.Code == "" {
			ferr.Snippet = sanitizeSnippet(body)
		}
		return nil, "", ferr
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("fetch media from %s: read: %w", u.Hostname(), err)
	}
	if int64(len(data)) > f.maxBytes {
		return nil, "", fmt.Errorf("fetch media from %s: exceeds %d bytes", u.Hostname(), f.maxBytes)
	}

	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	return data, contentType, nil
}

func (f *HTTPFetcher) hostAllowed(host string) bool {
	host = strings.ToLower(host)
	for _, s := range f.hostSuffixes {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}
