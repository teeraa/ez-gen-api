package gemini

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

// DescribeImages answers an instruction about several pictures of one subject (for example a
// product's photos). Files that are not usable pictures are left out; none left is an error.
func (a *StoryAnalyzer) DescribeImages(ctx context.Context, model, instruction string, images [][]byte, mimes []string) (string, error) {
	if a == nil || a.key == "" || strings.TrimSpace(model) == "" || a.client == nil {
		return "", &modelark.StoryAnalysisError{Code: "ANALYSIS_NOT_CONFIGURED", Message: "ยังไม่ได้ตั้งค่าโมเดลวิเคราะห์ กรุณาติดต่อผู้ดูแลระบบ", Definitive: true}
	}
	parts := []part{{Text: instruction}}
	for i, image := range images {
		if i >= len(mimes) {
			break
		}
		if len(image) == 0 || len(image) > 7<<20 || !strings.HasPrefix(mimes[i], "image/") {
			continue
		}
		parts = append(parts, part{InlineData: &inlineData{MIMEType: mimes[i], Data: base64.StdEncoding.EncodeToString(image)}})
	}
	if len(parts) == 1 {
		return "", withDetail(invalid(), "no supported image among %d", len(images))
	}
	// Thinking counts towards the output budget, so it is larger than the short answer needs.
	body, err := json.Marshal(request{Contents: []content{{Role: "user", Parts: parts}}, Generation: generationConfig{MaxOutputTokens: 8192}})
	if err != nil {
		return "", invalid()
	}
	data, err := a.generate(ctx, model, body)
	if err != nil {
		return "", err
	}
	return parseText(data)
}
