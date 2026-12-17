package facade

import "testing"

func TestFilmWholeEpisodeShotCounts(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"อยากปรับให้เหลือ 2 ช็อต ช็อตละ 10วินาที", "ทำเป็น 3 ฉาก", "ช็อตละ 8 วิ", "ลดเหลือ 4 ช็อต", "cut it to 2 shots", "10 seconds per shot", "ทุกฉากให้มืดลง", "แก้ให้เหลือฉากละช็อต", "เหลือสองช็อต"} {
		if !filmWholeEpisode(p) {
			t.Fatalf("whole-episode request asked back: %q", p)
		}
	}
	for _, p := range []string{"ฉาก 2 ให้กล้องซูมเข้า", "เปลี่ยนชุดมินจุนเป็นสีแดง", "ช็อต 3 พูดช้าลง"} {
		if filmWholeEpisode(p) {
			t.Fatalf("a positioned or element edit is not whole-episode: %q", p)
		}
	}
}
