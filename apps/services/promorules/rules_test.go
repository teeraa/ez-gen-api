package promorules

import "testing"

func ids(hits []Hit) map[string]string {
	out := map[string]string{}
	for _, h := range hits {
		out[h.RuleID] = h.Level
	}
	return out
}

func TestRulesCatchRiskyThaiClaims(t *testing.T) {
	cases := map[string]string{
		"ใส่สบายสุดๆ แมตช์ได้ทุกลุค":     "overclaim-superlative",
		"ปวดเท้าอยู่หรือเปล่า ลองคู่นี้": "medical-claim",
		"ส่วนตัวใส่ทุกวันเลย":            "fake-first-person",
		"หมดแล้วหมดเลย รีบกดเลย":         "urgency-pressure",
		"ก่อนหลังใช้ต่างกันมาก":          "before-after",
		"ดีที่สุดในไทย":                  "overclaim-superlative",
		"ขายไปแล้ว๑๐,๐๐๐ชิ้น":            "number-needs-proof",
	}
	for text, want := range cases {
		if _, ok := ids(Check(Input{Voiceover: text}))[want]; !ok {
			t.Fatalf("%q: want %s, got %+v", text, want, Check(Input{Voiceover: text}))
		}
	}
}

func TestRulesLeaveSafeCopyAlone(t *testing.T) {
	safe := "หารองเท้าแตะใส่สบายอยู่ใช่ไหม ลองคู่นี้สิ พื้นหนานุ่ม เดินสบาย เข้าได้ทุกลุค ใส่ได้ทั้งในบ้านและนอกบ้าน กดตะกร้าเลย"
	if hits := Check(Input{Voiceover: safe}); len(hits) != 0 {
		t.Fatalf("safe copy flagged: %+v", hits)
	}
	// Spec numbers the seller typed are facts, not claims; cotton 100% is a material, not a claim.
	if hits := Check(Input{Voiceover: "เก็บเย็นได้ 24 ชม. ลด 50% วันนี้", Facts: "เก็บความเย็น 24 ชม."}); len(hits) != 0 {
		t.Fatalf("facts flagged: %+v", hits)
	}
}

func TestOwnVoiceAndSceneScope(t *testing.T) {
	if Blocked(Check(Input{Voiceover: "ส่วนตัวใส่ทุกวัน", OwnVoice: true})) {
		t.Fatal("the seller's own voice may speak first person")
	}
	// First-person and urgency rules apply to what is spoken, not to the shot list.
	if hits := Check(Input{Scene: "ผู้หญิงลองใส่แล้วเดินออกไป รีบเดิน"}); len(hits) != 0 {
		t.Fatalf("scene flagged for spoken-only rules: %+v", hits)
	}
	hits := Check(Input{Scene: "ช็อตก่อนหลังใช้ เห็นผิวขาวขึ้น"})
	if !Blocked(hits) || hits[0].Where != WhereScene {
		t.Fatalf("before/after in the shots must block: %+v", hits)
	}
}
