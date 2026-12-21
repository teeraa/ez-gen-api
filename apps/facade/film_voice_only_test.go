package facade

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestFilmVoiceOnlyEdits(t *testing.T) {
	byID := map[string]*models.FilmElement{}
	sh := filmShot{ID: "s", Seconds: 5, Transition: "cut", Action: "Two men talk in the alley", Camera: "medium", Dialogue: []filmLine{{SpeakerID: "a", Line: "ดูชื่อผู้เช่าตรงนี้สิ"}}}
	hash := filmShotHash(&sh, byID, "cinematic")
	sh.Video = &filmVideo{Status: "succeeded", Hash: hash, RawKey: "raw", DubDialogue: filmCopyLines(sh.Dialogue)}

	next := sh
	next.Dialogue = []filmLine{{SpeakerID: "a", Line: "ดูชื่อคนเช่าตรงนี้", Emotion: "จริงจัง"}}
	if filmPictureChanged(&sh, &next, byID, "cinematic") {
		t.Fatal("a dialogue-only edit of a dubbed clip keeps the video")
	}
	if !filmVideoFresh(next.Video, &next, byID, "cinematic") {
		t.Fatal("the dubbed clip stays fresh after a dialogue edit")
	}
	next.Action = "The men run down the alley"
	if !filmPictureChanged(&sh, &next, byID, "cinematic") || filmVideoFresh(next.Video, &next, byID, "cinematic") {
		t.Fatal("an action edit still needs a new video")
	}

	native := sh
	v := *sh.Video
	v.Native = true
	native.Video = &v
	edited := native
	edited.Dialogue = []filmLine{{SpeakerID: "a", Line: "อีกประโยค"}}
	if !filmPictureChanged(&native, &edited, byID, "cinematic") {
		t.Fatal("a clip that speaks its own lines needs a new video for new words")
	}
}
