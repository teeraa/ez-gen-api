package modelark

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// CallbackPath is the route BytePlus calls when a video task changes status; the secret token
// follows it. Callbacks are not signed, so the token is what tells them from strangers' requests.
const CallbackPath = "/webhooks/byteplus/"

var callbackToken = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

// CallbackURL builds the callback_url sent with video tasks. Both values empty means callbacks are
// off and returns "". Errors never contain the token.
func CallbackURL(base, token string) (string, error) {
	if base == "" && token == "" {
		return "", nil
	}
	if base == "" || token == "" {
		return "", errors.New("ARK_CALLBACK_BASE_URL and ARK_CALLBACK_TOKEN must be set together")
	}
	if !callbackToken.MatchString(token) {
		return "", errors.New("ARK_CALLBACK_TOKEN must be 32-128 letters, digits, - or _")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("ARK_CALLBACK_BASE_URL must be a public https:// address without query or credentials")
	}
	return strings.TrimRight(base, "/") + CallbackPath + token, nil
}

type callbackClient struct {
	Client
	url string
}

// WithCallback asks the provider to call url when the tasks created by c change status. An empty
// url returns c unchanged.
func WithCallback(c Client, url string) Client {
	if url == "" {
		return c
	}
	return &callbackClient{c, url}
}

func (c *callbackClient) CreateTask(ctx context.Context, req CreateTaskRequest) (string, error) {
	req.CallbackURL = c.url
	return c.Client.CreateTask(ctx, req)
}
