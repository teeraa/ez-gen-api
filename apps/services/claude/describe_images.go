package claude

import (
	"context"
	"encoding/base64"
	"strings"
)

// DescribeImages answers an instruction about several pictures of one subject (for example a
// product's photos). Pictures the API does not take are left out; none left is an error.
func (a *StoryAnalyzer) DescribeImages(ctx context.Context, model, instruction string, images [][]byte, mimes []string) (string, error) {
	if !a.ready(model) {
		return "", notConfigured()
	}
	var content []block
	for i, image := range images {
		if i >= len(mimes) {
			break
		}
		mime := strings.ToLower(strings.TrimSpace(strings.SplitN(mimes[i], ";", 2)[0]))
		image, mime = fitImage(image, mime)
		if len(image) == 0 || len(image) > 5<<20 || !imageTypes[mime] {
			continue
		}
		content = append(content, block{Type: "image", Source: &source{Type: "base64", MediaType: mime, Data: base64.StdEncoding.EncodeToString(image)}})
	}
	if len(content) == 0 {
		return "", withDetail(invalid(), "no supported image among %d", len(images))
	}
	content = append(content, block{Type: "text", Text: instruction})
	return a.send(ctx, request{Model: model, MaxTokens: 2048, cutOK: true, Messages: []message{{Role: "user", Content: content}}})
}
