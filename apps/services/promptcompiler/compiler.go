// Package promptcompiler converts structured creative inputs into a provider-ready
// generation request. It is deliberately free of network calls and database
// access so it can be tested deterministically without external dependencies.
package promptcompiler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/characterdesign"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

// VideoPromptRuneLimit is an application safety limit, not a provider hard limit.
const VideoPromptRuneLimit = 16000

var ErrPromptBudget = errors.New("compiled video prompt exceeds application budget")

func ValidateVideoPrompt(prompt string) error {
	if utf8.RuneCountInString(prompt) > VideoPromptRuneLimit {
		return ErrPromptBudget
	}
	return nil
}

// Result is returned by Compile and contains everything needed to
// (a) submit a generation job and (b) store an immutable effective-inputs snapshot.
type Result struct {
	// CompiledPrompt is the final text prompt sent to the provider.
	CompiledPrompt string
	// NegativeInstructions mirrors negative tags also included in the provider text.
	NegativeInstructions string
	// ContentItems is the ordered list ready for the ModelArk CreateTaskRequest.
	ContentItems []modelark.ContentItem
	// ProviderModelID is the BytePlus API model identifier.
	ProviderModelID string
	// Resolution is the provider resolution string derived from the quality field.
	Resolution string
	// GenerateAudio indicates whether the model supports and should generate audio.
	GenerateAudio bool
	// Snapshot is a serialisable copy of the resolved inputs for storage.
	Snapshot EffectiveInputsSnapshot
}

// EffectiveInputsSnapshot is the immutable record stored in
// video_generation_jobs.effective_inputs (JSONB). Editing profiles after
// submission does not change this record.
type EffectiveInputsSnapshot struct {
	FilmedLook               FilmedLook `json:"filmedLook,omitempty"`
	PipelineRenderingVersion string     `json:"pipelineRenderingVersion,omitempty"`
	Dialogue                 string     `json:"dialogue,omitempty"`
	DialogueAudio            bool       `json:"dialogueAudio,omitempty"`
	VoiceSample              bool       `json:"voiceSample,omitempty"`
	// CharacterProfileID/Version mirror Characters[0] for rows written before
	// multi-character scenes.
	CharacterProfileID      string              `json:"characterProfileId,omitempty"`
	CharacterProfileVersion int                 `json:"characterProfileVersion,omitempty"`
	Characters              []SnapshotCharacter `json:"characters,omitempty"`
	StyleProfileID          string              `json:"styleProfileId,omitempty"`
	SceneID                 string              `json:"sceneId,omitempty"`
	Tags                    []SnapshotTag       `json:"tags,omitempty"`
	Assets                  []SnapshotAsset     `json:"assets,omitempty"`
	ModelID                 string              `json:"modelId"`
	Resolution              string              `json:"resolution"`
	CharacterSummary        string              `json:"characterSummary,omitempty"`
	StyleSummary            string              `json:"styleSummary,omitempty"`
	SceneSummary            string              `json:"sceneSummary,omitempty"`
}

type SnapshotCharacter struct {
	ProfileID string `json:"profileId"`
	Version   int    `json:"version"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
}

type SnapshotTag struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Category string `json:"category"`
}

type SnapshotAsset struct {
	UploadID string `json:"uploadId"`
	Role     string `json:"role"`
}

// Compile is deterministic: same inputs always produce the same output.
// It does not make network calls or read from the database.
func Compile(in Inputs, model modelark.ModelConfig) (*Result, error) {

	if utf8.RuneCountInString(in.Dialogue) > 1000 || (in.Dialogue != "" && !model.SupportsAudio) {
		return nil, errors.New("dialogue is not supported")
	}
	// ── 1. Validate asset support ──────────────────────────────────────────────
	mode, err := resolveMode(in.Assets)
	if err != nil {
		return nil, err
	}
	if mode == "image_video" && !model.SupportsImgVideo {
		return nil, errors.New("selected model does not support image-to-video")
	}

	// ── 2. Compile text prompt sections ──────────────────────────────────────
	controls, sections, negativeInstructions := assemblePrompt(in)

	compiledPrompt := composePrompt(controls, sections)
	if in.Dialogue != "" {
		compiledPrompt = dialogueInstruction(in, model.ProviderModelID) + ". " + compiledPrompt
	}
	if err := ValidateVideoPrompt(compiledPrompt); err != nil {
		return nil, err
	}

	// ── 3. Build content items (text first, then images in role order) ─────────
	items := []modelark.ContentItem{
		{Type: modelark.ContentTypeText, Text: compiledPrompt},
	}
	for _, asset := range in.Assets {
		role := toContentRole(asset.Role)
		ct := modelark.ContentTypeImageURL
		if strings.HasPrefix(asset.MimeType, "video/") {
			ct = modelark.ContentTypeVideoURL
		}
		items = append(items, modelark.ContentItem{
			Type: ct,
			URL:  asset.StorageKey, // facade replaces with a signed URL before submission
			Role: role,
		})
	}

	resolution := modelark.QualityToResolution(in.Quality)

	// ── 4. Build snapshot ─────────────────────────────────────────────────────
	snap := EffectiveInputsSnapshot{
		PipelineRenderingVersion: in.PipelineRenderingVersion,
		FilmedLook:               activeFilmedLook(in),
		Dialogue:                 in.Dialogue,
		DialogueAudio:            in.DialogueAudio && !in.VoiceSample && in.Dialogue != "",
		VoiceSample:              in.VoiceSample && in.Dialogue != "",
		ModelID:                  in.ModelID,
		Resolution:               resolution,
	}
	for i := range in.Characters {
		c := &in.Characters[i]
		snap.Characters = append(snap.Characters, SnapshotCharacter{
			ProfileID: c.ProfileID,
			Version:   c.ProfileVersion,
			Name:      c.Name,
			Summary:   buildCharacterDescription(c),
		})
	}
	if len(in.Characters) > 0 {
		first := &in.Characters[0]
		snap.CharacterProfileID = first.ProfileID
		snap.CharacterProfileVersion = first.ProfileVersion
		snap.CharacterSummary = buildCharacterDescription(first)
	}
	if in.Style != nil {
		snap.StyleProfileID = in.Style.ProfileID
		snap.StyleSummary = buildStyleDescription(in.Style, in.Scene)
	}
	if in.Scene != nil {
		snap.SceneID = in.Scene.SceneID
		snap.SceneSummary = in.Scene.Description
	}
	for _, tag := range in.Tags {
		snap.Tags = append(snap.Tags, SnapshotTag{
			ID:       tag.ID.String(),
			Slug:     tag.Slug,
			Category: string(tag.Category),
		})
	}
	for _, asset := range in.Assets {
		snap.Assets = append(snap.Assets, SnapshotAsset{
			UploadID: asset.UploadID,
			Role:     asset.Role,
		})
	}

	return &Result{
		CompiledPrompt:       compiledPrompt,
		NegativeInstructions: negativeInstructions,
		ContentItems:         items,
		ProviderModelID:      model.ProviderModelID,
		Resolution:           resolution,
		GenerateAudio:        model.SupportsAudio && (in.Dialogue != "" || (model.ProviderModelID != "dreamina-seedance-2-0-fast-260128" && model.ProviderModelID != "dreamina-seedance-2-0-260128")),
		Snapshot:             snap,
	}, nil
}

// ─── private helpers ─────────────────────────────────────────────────────────

// assemblePrompt builds the control and content sections of the text prompt. Compile and
// PromptUsage both use it, so a preflight budget always matches what Compile enforces.
func assemblePrompt(in Inputs) (controls, sections []string, negativeInstructions string) {
	controls = referenceControls(in.Assets, in.PipelineRenderingVersion, in.Subject, activeFilmedLook(in))
	if in.Scene != nil {
		if in.Scene.SettingOverride != "" {
			controls = append(controls, "Scene environment: "+in.Scene.SettingOverride)
		}
		if in.Scene.CameraOverride != "" {
			controls = append(controls, "Scene camera: "+in.Scene.CameraOverride)
		}
	}

	// 2a. Scene description / action (most specific — goes first)
	if in.Scene != nil {
		if in.Scene.ActionOverride != "" {
			sections = append(sections, in.Scene.ActionOverride)
		} else if in.Scene.Description != "" {
			sections = append(sections, in.Scene.Description)
		}
	}

	// 2b. Character appearance. Each description is labelled with the character's
	// name so the model can tell who is who, and capped so one verbose profile
	// cannot crowd the others out of the prompt limit.
	characterBudget := maxCharacterSectionRunes
	if n := len(in.Characters); n > 1 {
		characterBudget = maxCharacterSectionRunes / n
	}
	for i := range in.Characters {
		if desc := labelledCharacter(&in.Characters[i], buildCharacterDescription(&in.Characters[i])); desc != "" {
			sections = append(sections, truncateRunes(desc, characterBudget))
		}
	}

	// 2c. Style attributes — camera uses scene override when present
	if in.Style != nil {
		style := *in.Style
		if in.Scene != nil && in.Scene.CameraOverride != "" {
			style.CameraLanguage = ""
		}
		styleDesc := buildStyleDescription(&style, nil)
		if styleDesc != "" {
			sections = append(sections, styleDesc)
		}
	}

	// 2d. Non-negative tags contribute prompt tokens
	var positiveTagTokens []string
	var negativeTagTokens []string
	for _, tag := range in.Tags {
		if tag.Category == models.TagCategoryNegativeConstraint {
			negativeTagTokens = append(negativeTagTokens, tag.Name)
		} else {
			positiveTagTokens = append(positiveTagTokens, tag.Name)
		}
	}
	if len(positiveTagTokens) > 0 {
		sections = append(sections, strings.Join(positiveTagTokens, ", "))
	}

	// 2e. Consistency notes appended at the end of the character section
	for i := range in.Characters {
		if notes := in.Characters[i].ConsistencyNotes; notes != "" {
			sections = append(sections, truncateRunes(labelledCharacter(&in.Characters[i], notes), characterBudget))
		}
	}

	negativeInstructions = strings.Join(negativeTagTokens, ", ")
	if negativeInstructions != "" {
		controls = append(controls, "Constraints: "+negativeInstructions)
	}
	return controls, sections, negativeInstructions
}

// PromptUsage reports the runes the compiled prompt needs (controls, scene, characters and
// the spoken-dialogue instruction) against the application safety limit used by Compile.
func PromptUsage(in Inputs, model modelark.ModelConfig) (used, limit int) {
	controls, sections, _ := assemblePrompt(in)
	used = utf8.RuneCountInString(composePrompt(controls, sections))
	if in.Dialogue != "" {
		used += utf8.RuneCountInString(dialogueInstruction(in, model.ProviderModelID)) + 2
	}
	return used, VideoPromptRuneLimit
}

func composePrompt(controls, sections []string) string {
	if prompt, ok := composeFilmedPrompt(controls, sections); ok {
		return prompt
	}
	return strings.Join(append(controls, sections...), ". ")
}

// dialogueInstruction is the spoken-dialogue part of the prompt: the model speaks the line, or,
// with DialogueAudio, performs the line already spoken in audio 1 (lip-sync, no other speech).
func dialogueInstruction(in Inputs, providerModelID string) string {
	if in.VoiceSample {
		return nativeDialogue(in.Dialogue, providerModelID) + " " + VoiceGenderLine(in.VoiceGender, "The character who speaks") + SpeechEnd(in.SpeechSeconds, in.ClipSeconds, "the character stops talking, mouth closed")
	}
	if in.DialogueAudio {
		return dubbedDialogue(in.Dialogue)
	}
	return spokenDialogue(in.Dialogue, providerModelID)
}

// dubbedDialogue matches the film voice-first prompt: audio 1 is the finished dialogue track.
func dubbedDialogue(dialogue string) string {
	quoted, _ := json.Marshal(dialogue)
	return "Audio 1 is the finished dialogue track of this shot. The character lip-syncs to audio 1: lips move only while the line plays in audio 1 and rest closed in the silences; facial expression and body language match the emotion heard in audio 1. Do not add other speech, no subtitles. Line in audio 1: " + string(quoted)
}

// nativeDialogue matches the film menu's native speech prompt: audio 1 is only a voice sample, the
// model speaks the line itself in that voice. The dub-over-the-clip method it replaces left the
// lips moving out of time with the pasted line.
func nativeDialogue(dialogue, providerModelID string) string {
	return "Audio 1 is only a voice sample of the character: the character speaks with exactly this voice timbre, age and accent; do not play audio 1 itself. " +
		spokenDialogue(dialogue, providerModelID) +
		". These quoted words are the only speech, word for word, starting within the first second; no narration, no English speech, no extra words. Lips match the spoken words; facial expression and body language match the line. No background music, no subtitles."
}

// VoiceGenderLine names the gender heard in the voice sample: the video model otherwise picks a
// voice from the picture and the mood and can turn a man's sample into a woman's voice.
func VoiceGenderLine(gender, who string) string {
	switch gender {
	case "male":
		return who + " has a low adult male voice like audio 1, never a woman's or a child's voice. "
	case "female":
		return who + " has an adult female voice like audio 1, never a man's or a child's voice. "
	}
	return ""
}

// SpeechEnd says when the speech is over and keeps the rest of the clip free of speech. Seedance
// fills a clip: a line that ends early is followed by words of its own (a repeated phrase, a
// sign-off, a call to action). speechEnd is where the last word ends at the latest (0 = unknown).
func SpeechEnd(speechEnd float64, clipSeconds int, silent string) string {
	out := "After the last quoted word nobody speaks again: no added, repeated or improvised words, no sign-off, no humming. "
	if speechEnd <= 0 || clipSeconds <= 0 {
		return out
	}
	end := math.Min(speechEnd+0.5, float64(clipSeconds)-0.3)
	if float64(clipSeconds)-end < 0.8 {
		return out + "The last word ends just before the clip ends. "
	}
	return out + fmt.Sprintf("The words are over by about %.1f s at the latest; from then until the end of the %d-second clip %s and no voice is heard, only natural sounds. ", end, clipSeconds, silent)
}

func spokenDialogue(dialogue, providerModelID string) string {
	quoted, _ := json.Marshal(dialogue)
	if providerModelID == ThaiDialogueModel && predominantlyThaiDialogue(dialogue) {
		// Seedance 2.5 distinguishes dialogue with braces and a language prefix.
		return "Spoken dialogue, say these exact words with natural lip sync and native audio, not subtitles; clear native Thai pronunciation, natural unhurried pace: {Thai: " + string(quoted) + "}"
	}
	return "Spoken dialogue, say these exact words with natural lip sync and native audio, not subtitles: " + string(quoted)
}

// PredominantlyThai reports whether a line is mostly Thai (the film menu uses the same Seedance 2.5
// dialogue format as the studio pipeline).
func PredominantlyThai(text string) bool { return predominantlyThaiDialogue(text) }

// ThaiDialogueModel is the provider model that reads dialogue as {Thai: "..."}.
const ThaiDialogueModel = "dreamina-seedance-2-5-260628"

// A language hint is conservative: brands or short Thai fragments inside another
// language must not relabel the whole utterance. Marks and repetition signs do not
// contribute to the majority, and every spoken word remains untouched.
func predominantlyThaiDialogue(text string) bool {
	thai, other := 0, 0
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.Is(unicode.Thai, r) {
			if r != 'ฯ' && r != 'ๆ' {
				thai++
			}
		} else {
			other++
		}
	}
	return thai > other
}

func activeFilmedLook(in Inputs) FilmedLook {
	if in.PipelineRenderingVersion != PipelineFilmedHumanVideoVersion || (in.FilmedLook != FilmedLookNatural && in.FilmedLook != FilmedLookCinematic) {
		return ""
	}
	for _, asset := range in.Assets {
		if (asset.PreserveScene || asset.PoseCasting) && !strings.HasPrefix(asset.MimeType, "video/") && toContentRole(asset.Role) == modelark.RoleReferenceImage {
			return in.FilmedLook
		}
	}
	return ""
}

// SubjectProduct marks a Marketplace promo clip: the reference images are photos of the product
// being sold, so it must appear unchanged (no redesign) rather than as a character.
const SubjectProduct = "product"

// productControl keeps an advertised product true to its photos across the whole clip.
const productControl = "This is a product advertisement. The advertised product appears exactly as in its reference photos in every shot, sharp, well lit and clearly recognisable, with stable shape, size, colours and legible branding; exactly one unit (one pair for footwear) in one colour, no lineup of variants; rigid parts never bend, stretch, melt or morph; never duplicate or replace it, never add claims, prices or extra text onto it, and never copy shop logos or watermarks from the photos. Real-world physics, natural hands and props, commercial-grade lighting, smooth deliberate camera motion"

// subjectNonHuman reports whether the pipeline subject is an animal or creature.
func subjectNonHuman(subject string) bool { return subject == "animal" || subject == "creature" }

func subjectNoun(subject string) string {
	if subject == "creature" {
		return "creature"
	}
	return "animal"
}

func referenceControls(assets []AssetRef, pipelineRenderingVersion, subject string, looks ...FilmedLook) []string {
	var look FilmedLook
	if pipelineRenderingVersion == PipelineFilmedHumanVideoVersion && len(looks) > 0 && (looks[0] == FilmedLookNatural || looks[0] == FilmedLookCinematic) {
		look = looks[0]
	}
	nonHuman := subjectNonHuman(subject)
	product := subject == SubjectProduct
	// Only the realistic pipeline treatments ask for photographic footage; the others keep the
	// selected stylized art direction, so an animal stays a stylized animal, not a real one.
	realistic := pipelineRenderingVersion == PipelineFilmedHumanVideoVersion || pipelineRenderingVersion == PipelineCinematicVideoVersion
	noun := subjectNoun(subject)
	sceneLook := false
	var controls []string
	imageIndex := 0
	hasImageSubject := false
	for _, asset := range assets {
		if strings.HasPrefix(asset.MimeType, "video/") {
			continue
		}
		imageIndex++
		switch toContentRole(asset.Role) {
		case modelark.RoleFirstFrame:
			hasImageSubject = true
			controls = append(controls, fmt.Sprintf("Image %d: preserve the complete supplied starting frame, including its composition and background, as the video start", imageIndex))
		case modelark.RoleLastFrame:
			controls = append(controls, fmt.Sprintf("Image %d: preserve the complete supplied ending frame, including its composition and background, as the video end", imageIndex))
		case modelark.RoleReferenceImage:
			hasImageSubject = true
			if product {
				controls = append(controls, fmt.Sprintf("Image %d: photo of the real product being advertised. Show exactly this product: same shape, proportions, colours, materials, packaging, label, logo and printed text; do not redesign, recolour, restyle or invent text on it. Its background is not the scene", imageIndex))
			} else if subject == "creature" && realistic {
				controls = append(controls, fmt.Sprintf("Image %d: appearance reference for the fantasy creature's design, markings, colours and build. Keep it the same fantasy creature with exactly the features and anatomy shown in the image, adding none it does not have, rendered as a believable photoreal live-action film creature; never an ordinary real animal such as a snake, lizard, crocodile or komodo dragon, never a person, an upright humanoid, or a cartoon character.", imageIndex))
			} else if subject == "creature" {
				controls = append(controls, fmt.Sprintf("Image %d: appearance reference for the fantasy creature only. Keep it the same creature with exactly its own anatomy and features from the image, adding none it does not have, in the selected art style; never replace it with an ordinary real animal, a human or a person in a costume.", imageIndex))
			} else if nonHuman && realistic {
				controls = append(controls, fmt.Sprintf("Image %d: appearance reference for the %s's species, markings, colours and build only. Keep it the same real, photographic %s with true-to-life %s anatomy and its natural species-correct stance (a four-legged animal stays on all four legs); do not turn it into a person, a human, an upright humanoid, or a cartoon, CG or 3D character.", imageIndex, noun, noun, noun))
			} else if nonHuman {
				controls = append(controls, fmt.Sprintf("Image %d: appearance reference for the %s only. Keep it the same %s with its own %s anatomy in the selected art style; never replace it with a human or a person in a costume.", imageIndex, noun, noun, noun))
			} else if pipelineRenderingVersion == PipelineFilmedHumanVideoVersion && asset.PoseCasting && look != "" {
				sceneLook = true
				controls = append(controls, filmedPoseCastingTemplate(look, imageIndex))
			} else if pipelineRenderingVersion == PipelineFilmedHumanVideoVersion && asset.PreserveScene && look != "" {
				sceneLook = true
				controls = append(controls, filmedTemplate(look, imageIndex))
			} else if pipelineRenderingVersion == PipelineFilmedHumanVideoVersion && asset.PreserveScene {
				controls = append(controls, fmt.Sprintf("Image %d: complete scene design and composition guide. Preserve subject placement, pose, camera framing and the scene background/environment while continuing the described action. Preserve face/body geometry, haircut and outfit without beautification or identity drift. Replace CG shading, materials and drawn skin with filmed-human appearance. Re-render the scene naturally; this reference does not guarantee a pixel-exact start frame.", imageIndex))
			} else if pipelineRenderingVersion == PipelineFilmedHumanVideoVersion {
				controls = append(controls, fmt.Sprintf("Image %d: casting/design guide for face/body geometry, haircut and outfit only; no beautification or identity drift. Exclude its shading, CG materials, drawn skin, pose and background. Not a texture/style/start frame; follow scene setting, action and camera.", imageIndex))
			} else {
				controls = append(controls, fmt.Sprintf("Image %d: use only the subject appearance as a visual reference; exclude its source background. Do not infer the scene environment from this reference. Use the existing scene description and any explicit scene environment override; when neither specifies an environment, no specific replacement environment is prescribed", imageIndex))
			}
		}
	}
	if hasImageSubject && sceneLook {
		return controls
	}
	if hasImageSubject && product {
		return append(controls, productControl)
	}
	if hasImageSubject && subject == "creature" {
		if realistic {
			controls = append(controls, "The fantasy creature performs as itself with believable movement for its own anatomy, photoreal skin, hide, scales, feathers or fur as in the reference, and keeps exactly the features of the reference in every frame, adding none; it never turns into an ordinary real animal such as a snake, lizard, crocodile or komodo dragon, and is never a human actor or a person in a costume. Motivated natural lighting, real shadows and camera motion; no cartoon, toy, plastic or doll look.")
		} else {
			controls = append(controls, "The creature performs as itself in the selected art style, keeping exactly the features of the reference and adding none, never turning into an ordinary real animal or a different creature; it is never a human or a person in a costume, and keeps its own creature face and body, not a human one.")
		}
		return controls
	}
	if hasImageSubject && nonHuman {
		if realistic {
			controls = append(controls, fmt.Sprintf("The %s performs as itself with natural %s movement and photoreal fur, skin, scales or feathers; it is never a human actor, a person in a costume or mascot suit, has no human face or hands, keeps its real number of legs (four for a cat or dog) and its natural species stance. Motivated natural lighting, real shadows and camera motion; no CG, cartoon, 3D-render, plastic or doll look.", noun, noun))
		} else {
			controls = append(controls, fmt.Sprintf("The %s performs as itself in the selected art style with natural %s movement and its real number of legs; it is never a human or a person in a costume, and keeps its own %s face and body, not a human one.", noun, noun, noun))
		}
		return controls
	}
	if hasImageSubject && pipelineRenderingVersion == PipelineFilmedHumanVideoVersion {
		controls = append(controls, filmedHumanControl)
	} else if hasImageSubject && pipelineRenderingVersion == PipelineCinematicVideoVersion {
		controls = append(controls, "Reference face/body/hair/clothes identity only, not style. Photoreal live-action film humans: skin microtexture/imperfections, hair/fabric; grounded weight/motion, expressions, blinks, natural lip sync. Turn matte CG to human materials. Motivated lighting, natural shadows, optical depth, subtle motion blur. No CG/cartoon/plastic/doll; follow scene camera/framing.")
	} else if hasImageSubject && (pipelineRenderingVersion == characterdesign.PipelineRealisticCompilerVersion || pipelineRenderingVersion == characterdesign.PipelineSoftRealisticCompilerVersion || pipelineRenderingVersion == characterdesign.PipelineSemiRealisticCompilerVersion || pipelineRenderingVersion == characterdesign.PipelinePolished3DCompilerVersion || pipelineRenderingVersion == characterdesign.PipelineStylized3DCompilerVersion) {
		controls = append(controls, "Render the fictional character as a photorealistic live-action human: realistic skin texture, hair, fabric, natural motion and cinematic lighting. Preserve similar facial structure, body proportions, hairstyle and clothing with stable identity and coherent anatomy. Replace digital reference rendering with live-action realism; avoid cartoon or plastic CG appearance.")
	} else if hasImageSubject && pipelineRenderingVersion == characterdesign.PipelineCompilerVersion {
		controls = append(controls, "Render the fictional character with realistic cinematic CG lighting, material response and natural motion, coherent anatomy and stable facial identity. Preserve the designed face, proportions, hair and clothing; add believable physical detail without replacing the character with a real person. Retain explicit anime, illustration or clay styling while making motion and lighting physically convincing")
	} else if hasImageSubject {
		controls = append(controls, "Maintain referenced character facial structure, proportions, hair and clothing across frames unless explicitly changed. Animate with natural believable motion, coherent anatomy, physically plausible lighting and material response, and temporal stability without facial drift or flicker. Preserve the selected visual style, including stylized animation; do not reinterpret it as live action")
	}
	return controls
}

func resolveMode(assets []AssetRef) (string, error) {
	for _, a := range assets {
		if a.Role == "first_frame" {
			return "image_video", nil
		}
	}
	return "text", nil
}

const (
	maxCharacterSectionRunes = 750
)

func labelledCharacter(c *CharacterInputs, text string) string {
	if text == "" {
		return ""
	}
	if c.Name == "" {
		return text
	}
	return c.Name + ": " + text
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func buildCharacterDescription(c *CharacterInputs) string {
	var parts []string
	if c.Appearance != "" {
		parts = append(parts, c.Appearance)
	}
	if c.Hairstyle != "" {
		parts = append(parts, c.Hairstyle+" hair")
	}
	if c.Clothing != "" {
		parts = append(parts, "wearing "+c.Clothing)
	}
	if c.Accessories != "" {
		parts = append(parts, c.Accessories)
	}
	if c.DefiningFeatures != "" {
		parts = append(parts, c.DefiningFeatures)
	}
	return strings.Join(parts, ", ")
}

func buildStyleDescription(s *StyleInputs, scene *SceneInputs) string {
	var parts []string
	if s.VisualStyle != "" {
		parts = append(parts, s.VisualStyle)
	}
	if s.ColorPalette != "" {
		parts = append(parts, s.ColorPalette+" color palette")
	}

	// Camera: scene override takes precedence over style profile
	camera := s.CameraLanguage
	if scene != nil && scene.CameraOverride != "" {
		camera = scene.CameraOverride
	}
	if camera != "" {
		parts = append(parts, camera)
	}

	// Setting: scene override takes precedence
	setting := ""
	if scene != nil && scene.SettingOverride != "" {
		setting = scene.SettingOverride
	}
	if setting != "" {
		parts = append(parts, setting)
	}

	// Lighting comes from style unless scene overrides setting entirely
	if s.Lighting != "" {
		parts = append(parts, s.Lighting+" lighting")
	}

	mood := s.Mood
	if mood != "" {
		parts = append(parts, mood+" mood")
	}
	if s.QualityNotes != "" {
		parts = append(parts, s.QualityNotes)
	}
	return strings.Join(parts, ", ")
}

func toContentRole(role string) modelark.ContentRole {
	switch role {
	case "first_frame":
		return modelark.RoleFirstFrame
	case "last_frame":
		return modelark.RoleLastFrame
	case "reference":
		return modelark.RoleReferenceImage
	default:
		return modelark.RoleReferenceImage
	}
}
