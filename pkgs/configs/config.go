package configs

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	// Point prices for AI features outside Director/Film (see facade.PointPrices).
	AIPointsEnabled     bool
	AIChatMessagePoints int
	AIVideoPoints       int
	AIVideoDraftPoints  int
	// Edit mode of สร้างวิดีโอ sends the clip back as input video, which BytePlus bills as
	// (input + output) seconds at its with-video token rate: about 1.2x a new clip of that length.
	AIVideoEditPoints      int
	AIVideoEditDraftPoints int
	AIImagePoints          int
	AIStoryAnalysisPoints  int
	AIEditorAnalysisPoints int
	AIEditorEditPoints     int
	AIVoicePoints          int
	AITextSuggestionPoints int
	DirectorStoryPoints    int
	DirectorImagePoints    int
	DirectorVideoPoints    int
	DirectorDraftPoints    int
	DirectorImageRefs      int
	DirectorFaceMode       string
	DirectorSampleBaseURL  string
	DirectorStoryProvider  string
	// FilmDirectorAgent: the film chat plans whole episodes in stages (FILM_DIRECTOR_AGENT, on unless "off").
	FilmDirectorAgent bool
	// FilmFaceRecipe (FILM_FACE_RECIPE) chooses the reference sent for person characters in
	// realistic/cinematic films: "faceless" (default), "stylized" (painted face, real costume) or
	// "portrait" (the portrait itself, face included). An experiment knob.
	FilmFaceRecipe string
	// FilmFaceMode (FILM_VIDEO_HUMAN_FACE_MODE) is sent to Seedance as human_face_mode when set.
	FilmFaceMode string
	// FilmDirectorAudit: the director reviews its plan before saving it (FILM_DIRECTOR_AUDIT, on unless "off").
	FilmDirectorAudit bool
	// FilmTranslateModel: model of the Thai view of shot directions (FILM_TRANSLATE_MODEL; empty =
	// the planner model, or GEMINI_MODEL / CLAUDE_MODEL with FILM_TRANSLATE_PROVIDER).
	FilmTranslateModel string
	// FilmTranslateProvider (FILM_TRANSLATE_PROVIDER): "gemini" or "claude" translates with that
	// provider; empty uses the story planner.
	FilmTranslateProvider string
	// SubjectClassifyModel (SUBJECT_CLASSIFY_MODEL, default GEMINI_MODEL): Gemini model that reads an
	// "auto" character description as human, animal or creature; "off" uses the keywords only.
	SubjectClassifyModel string
	// DirectorStoryModel (DIRECTOR_STORY_MODEL) overrides the planner's model only, so the editor AI
	// can keep CLAUDE_MODEL / GEMINI_MODEL.
	DirectorStoryModel string
	DirectorWorkers    int
	// FilmWorkers (FILM_WORKERS, default 2) run film jobs; 0 turns this process's film worker off,
	// for an extra API process that shares the database with the one that should run the jobs.
	FilmWorkers             int
	DirectorProjectParallel int

	EditorAIEnabled bool
	GeminiAPIKey    string
	// BytePlus Seed Audio (text-to-speech); empty key turns voice generation off.
	VoiceAPIKey         string
	VoiceBaseURL        string
	GeminiModel         string
	GeminiModelVersion  string
	WhisperPython       string
	WhisperRunner       string
	WhisperModelPath    string
	WhisperModelVersion string
	WhisperDevice       string
	WhisperComputeType  string
	WhisperLanguage     string
	EditorASRProvider   string
	TyphoonPython       string
	TyphoonRunner       string
	TyphoonModelPath    string
	TyphoonModelVersion string
	ASRGeminiModel      string
	ASRGeminiVersion    string

	// AI chat editor (experimental). Provider: gemini (default) or claude.
	EditorAIChatEnabled  bool
	EditorAIChatProvider string
	// EditorAIProvider runs the AI editor's analysis and auto-edit: gemini (default) or claude.
	EditorAIProvider   string
	EditorAIChatModels string
	// EDITOR_MAX_SOURCE_MB: largest video/audio accepted by chunked upload (default 500);
	// files above storage's 50 MB are compressed to fit before storing.
	EditorMaxSourceMB int64
	AnthropicAPIKey   string
	ClaudeModel       string

	Port string
	Env  string

	DatabaseURL          string
	DatabaseMaxOpenConns int
	DatabaseMaxIdleConns int

	JWTSecret      string
	JWTExpiryHours int

	// Supabase project credentials
	SupabaseURL            string
	SupabaseAnonKey        string
	SupabaseServiceRoleKey string

	ArkImageAPIKey              string
	ArkImageBaseURL             string
	ArkImageModel               string
	ArkStoryAnalysisModel       string
	ArkStoryAnalysisAPIKey      string
	ArkStoryAnalysisBaseURL     string
	ArkReferenceAnalysisModel   string
	ArkReferenceAnalysisAPIKey  string
	ArkReferenceAnalysisBaseURL string
	ArkAPIKey                   string
	ArkBaseURL                  string
	ArkDefaultModel             string
	ArkRequestTimeout           time.Duration
	ArkPollIntervalSeconds      int
	// BytePlus calls <ArkCallbackBaseURL>/webhooks/byteplus/<ArkCallbackToken> when a video task
	// changes status. Both empty turns callbacks off and leaves polling as it is. With callbacks,
	// ArkCallbackPollSeconds is how often a running task is still asked about, in case one is lost.
	ArkCallbackBaseURL     string
	ArkCallbackToken       string
	ArkCallbackPollSeconds int

	StorageProvider    string
	StorageBucket      string
	StorageImageBucket string
	StorageRegion      string
	StorageAccessKey   string
	StorageSecretKey   string
	StorageCDNBaseURL  string

	// FFmpegFontFile is the font used for text overlays in storyboard exports.
	FFmpegFontFile string

	CORSAllowedOrigins string

	// PublicWebBaseURL is the frontend origin used to build share links (<base>/s/<token>).
	PublicWebBaseURL string
	// PublicRateLimitPerMinute caps unauthenticated requests per client IP.
	PublicRateLimitPerMinute int
	// TrustedProxies lists the web servers (IPs or CIDRs) allowed to name the visitor's
	// address in X-Client-IP. Every visitor reaches this API through the web server, so
	// without it all per-IP limits share one bucket.
	TrustedProxies []string

	RateLimitJobsPerMinute   int
	MaxConcurrentJobsPerUser int

	// Sign in with Google (OAuth client of type "Web application"). All three empty turns it off. The
	// redirect URL is <web origin>/api/auth/google/callback and must be registered on the client.
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	// Log in with Facebook (Meta app with Facebook Login). All three empty turns it off. The redirect
	// URL is <web origin>/api/auth/facebook/callback and must be registered on the app.
	FacebookAppID       string
	FacebookAppSecret   string
	FacebookRedirectURL string
	// PasswordSignup keeps new accounts with an email and password open next to Google (the default).
	// Their email is never checked; AUTH_PASSWORD_SIGNUP=false leaves new accounts to Google and Facebook.
	// Without Google they are always open.
	PasswordSignup bool
	// Cloudflare Turnstile (human check on the password sign-in and sign-up forms). Both empty = off.
	TurnstileSiteKey   string
	TurnstileSecretKey string

	// TikTok for Developers app (Login Kit + Content Posting API). All three empty turns the
	// "send to TikTok" feature off. The redirect URL must match one registered on the app.
	TikTokClientKey    string
	TikTokClientSecret string
	TikTokRedirectURL  string

	// DevUserID is injected by DevAuth middleware when auth is disabled.
	// Set to any UUID in .env for local development.
	DevUserID string
}

func Load() *Config {
	return &Config{
		EditorAIEnabled:     strings.EqualFold(os.Getenv("EDITOR_AI_ENABLED"), "true"),
		GeminiAPIKey:        os.Getenv("GEMINI_API_KEY"),
		VoiceAPIKey:         os.Getenv("BYTEPLUS_VOICE_API_KEY"),
		VoiceBaseURL:        getEnv("BYTEPLUS_VOICE_BASE_URL", "https://voice.ap-southeast-1.bytepluses.com"),
		GeminiModel:         getEnv("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		GeminiModelVersion:  os.Getenv("GEMINI_MODEL_VERSION"),
		WhisperPython:       os.Getenv("WHISPER_PYTHON"),
		WhisperRunner:       getEnv("WHISPER_RUNNER", "scripts/whisper/transcribe.py"),
		WhisperModelPath:    os.Getenv("WHISPER_MODEL_PATH"),
		WhisperModelVersion: os.Getenv("WHISPER_MODEL_VERSION"),
		WhisperDevice:       getEnv("WHISPER_DEVICE", "cpu"),
		WhisperComputeType:  getEnv("WHISPER_COMPUTE_TYPE", "int8"),
		WhisperLanguage:     os.Getenv("WHISPER_LANGUAGE"),
		EditorASRProvider:   strings.ToLower(strings.TrimSpace(getEnv("EDITOR_ASR_PROVIDER", "whisper"))),
		TyphoonPython:       os.Getenv("TYPHOON_PYTHON"),
		TyphoonRunner:       getEnv("TYPHOON_RUNNER", "scripts/typhoon/transcribe.py"),
		TyphoonModelPath:    os.Getenv("TYPHOON_MODEL_PATH"),
		TyphoonModelVersion: os.Getenv("TYPHOON_MODEL_VERSION"),
		// Hosted Gemini ASR (EDITOR_ASR_PROVIDER=gemini). Falls back to the chat/vision
		// Gemini model/version so one GEMINI_* pin configures all Gemini usage.
		ASRGeminiModel:   getEnv("GEMINI_ASR_MODEL", getEnv("GEMINI_MODEL", "gemini-3.5-flash-lite")),
		ASRGeminiVersion: getEnv("GEMINI_ASR_MODEL_VERSION", os.Getenv("GEMINI_MODEL_VERSION")),
		Port:             getEnv("PORT", "8080"),
		Env:              getEnv("ENV", "development"),

		EditorAIChatEnabled:  strings.EqualFold(os.Getenv("EDITOR_AI_CHAT_ENABLED"), "true"),
		EditorAIChatProvider: strings.ToLower(strings.TrimSpace(getEnv("EDITOR_AI_CHAT_PROVIDER", "gemini"))),
		EditorAIChatModels:   os.Getenv("EDITOR_AI_CHAT_MODELS"),
		EditorAIProvider:     strings.ToLower(strings.TrimSpace(getEnv("EDITOR_AI_PROVIDER", "gemini"))),
		EditorMaxSourceMB:    int64(getEnvInt("EDITOR_MAX_SOURCE_MB", 500)),
		AnthropicAPIKey:      os.Getenv("ANTHROPIC_API_KEY"),
		ClaudeModel:          os.Getenv("CLAUDE_MODEL"),

		DatabaseURL:          mustEnv("DATABASE_URL"),
		DatabaseMaxOpenConns: getEnvInt("DATABASE_MAX_OPEN_CONNS", 25),
		DatabaseMaxIdleConns: getEnvInt("DATABASE_MAX_IDLE_CONNS", 5),

		JWTSecret:      mustEnv("JWT_SECRET"),
		JWTExpiryHours: getEnvInt("JWT_EXPIRY_HOURS", 24),

		SupabaseURL:            os.Getenv("SUPABASE_URL"),
		SupabaseAnonKey:        os.Getenv("SUPABASE_ANON_KEY"),
		SupabaseServiceRoleKey: os.Getenv("SUPABASE_SERVICE_ROLE_KEY"),

		ArkImageAPIKey:              getEnv("ARK_IMAGE_API_KEY", os.Getenv("ARK_API_KEY")),
		ArkImageBaseURL:             getEnv("ARK_IMAGE_BASE_URL", getEnv("ARK_BASE_URL", "https://ark.ap-southeast.bytepluses.com/api/v3")),
		ArkImageModel:               getEnv("ARK_IMAGE_MODEL", "seedream-5-0-260128"),
		AIPointsEnabled:             getEnv("AI_POINTS_ENABLED", "true") != "false",
		AIChatMessagePoints:         getEnvInt("AI_CHAT_MESSAGE_POINTS", 3),
		AIVideoPoints:               getEnvInt("AI_VIDEO_POINTS", getEnvInt("DIRECTOR_VIDEO_POINTS", 20)),
		AIVideoDraftPoints:          getEnvInt("AI_VIDEO_DRAFT_POINTS", getEnvInt("DIRECTOR_VIDEO_DRAFT_POINTS", 8)),
		AIVideoEditPoints:           getEnvInt("AI_VIDEO_EDIT_POINTS", 25),
		AIVideoEditDraftPoints:      getEnvInt("AI_VIDEO_EDIT_DRAFT_POINTS", 10),
		AIImagePoints:               getEnvInt("AI_IMAGE_POINTS", getEnvInt("DIRECTOR_IMAGE_POINTS", 3)),
		AIStoryAnalysisPoints:       getEnvInt("AI_STORY_ANALYSIS_POINTS", getEnvInt("DIRECTOR_STORY_POINTS", 4)),
		AIEditorAnalysisPoints:      getEnvInt("AI_EDITOR_ANALYSIS_POINTS", 10),
		AIEditorEditPoints:          getEnvInt("AI_EDITOR_EDIT_POINTS", 3),
		AIVoicePoints:               getEnvInt("AI_VOICE_POINTS", 2),
		AITextSuggestionPoints:      getEnvInt("AI_TEXT_SUGGESTION_POINTS", 2),
		DirectorStoryPoints:         getEnvInt("DIRECTOR_STORY_POINTS", 4),
		DirectorImagePoints:         getEnvInt("DIRECTOR_IMAGE_POINTS", 3),
		DirectorVideoPoints:         getEnvInt("DIRECTOR_VIDEO_POINTS", 20),
		DirectorDraftPoints:         getEnvInt("DIRECTOR_VIDEO_DRAFT_POINTS", 8),
		DirectorImageRefs:           getEnvInt("DIRECTOR_IMAGE_MAX_REFERENCES", 4),
		DirectorFaceMode:            strings.TrimSpace(os.Getenv("DIRECTOR_VIDEO_HUMAN_FACE_MODE")),
		DirectorSampleBaseURL:       strings.TrimRight(strings.TrimSpace(os.Getenv("DIRECTOR_SAMPLE_BASE_URL")), "/"),
		DirectorStoryProvider:       strings.ToLower(strings.TrimSpace(os.Getenv("DIRECTOR_STORY_PROVIDER"))),
		FilmDirectorAgent:           !strings.EqualFold(strings.TrimSpace(os.Getenv("FILM_DIRECTOR_AGENT")), "off"),
		FilmFaceRecipe:              strings.ToLower(strings.TrimSpace(os.Getenv("FILM_FACE_RECIPE"))),
		FilmFaceMode:                strings.TrimSpace(os.Getenv("FILM_VIDEO_HUMAN_FACE_MODE")),
		FilmDirectorAudit:           !strings.EqualFold(strings.TrimSpace(os.Getenv("FILM_DIRECTOR_AUDIT")), "off"),
		FilmTranslateModel:          strings.TrimSpace(os.Getenv("FILM_TRANSLATE_MODEL")),
		FilmTranslateProvider:       strings.ToLower(strings.TrimSpace(os.Getenv("FILM_TRANSLATE_PROVIDER"))),
		SubjectClassifyModel:        strings.TrimSpace(getEnv("SUBJECT_CLASSIFY_MODEL", getEnv("GEMINI_MODEL", "gemini-3.5-flash-lite"))),
		DirectorStoryModel:          strings.TrimSpace(os.Getenv("DIRECTOR_STORY_MODEL")),
		DirectorWorkers:             getEnvInt("DIRECTOR_WORKERS", 10),
		FilmWorkers:                 getEnvInt("FILM_WORKERS", 2),
		DirectorProjectParallel:     getEnvInt("DIRECTOR_MAX_PARALLEL_PER_PROJECT", 6),
		ArkStoryAnalysisModel:       strings.TrimSpace(os.Getenv("ARK_STORY_ANALYSIS_MODEL")),
		ArkStoryAnalysisAPIKey:      getEnv("ARK_STORY_ANALYSIS_API_KEY", getEnv("ARK_REFERENCE_ANALYSIS_API_KEY", getEnv("ARK_IMAGE_API_KEY", os.Getenv("ARK_API_KEY")))),
		ArkStoryAnalysisBaseURL:     getEnv("ARK_STORY_ANALYSIS_BASE_URL", getEnv("ARK_REFERENCE_ANALYSIS_BASE_URL", getEnv("ARK_IMAGE_BASE_URL", getEnv("ARK_BASE_URL", "https://ark.ap-southeast.bytepluses.com/api/v3")))),
		ArkReferenceAnalysisModel:   strings.TrimSpace(os.Getenv("ARK_REFERENCE_ANALYSIS_MODEL")),
		ArkReferenceAnalysisAPIKey:  getEnv("ARK_REFERENCE_ANALYSIS_API_KEY", getEnv("ARK_IMAGE_API_KEY", os.Getenv("ARK_API_KEY"))),
		ArkReferenceAnalysisBaseURL: getEnv("ARK_REFERENCE_ANALYSIS_BASE_URL", getEnv("ARK_IMAGE_BASE_URL", getEnv("ARK_BASE_URL", "https://ark.ap-southeast.bytepluses.com/api/v3"))),
		ArkAPIKey:                   os.Getenv("ARK_API_KEY"),
		ArkBaseURL:                  getEnv("ARK_BASE_URL", "https://ark.ap-southeast.bytepluses.com"),
		ArkDefaultModel:             os.Getenv("ARK_DEFAULT_MODEL"),
		ArkRequestTimeout:           time.Duration(getEnvInt("ARK_REQUEST_TIMEOUT_SECONDS", 300)) * time.Second,
		ArkPollIntervalSeconds:      getEnvInt("ARK_POLL_INTERVAL_SECONDS", 5),
		ArkCallbackBaseURL:          strings.TrimSpace(os.Getenv("ARK_CALLBACK_BASE_URL")),
		ArkCallbackToken:            strings.TrimSpace(os.Getenv("ARK_CALLBACK_TOKEN")),
		ArkCallbackPollSeconds:      getEnvInt("ARK_CALLBACK_POLL_SECONDS", 60),

		StorageProvider:    os.Getenv("STORAGE_PROVIDER"),
		StorageBucket:      os.Getenv("STORAGE_BUCKET"),
		StorageImageBucket: getEnv("STORAGE_IMAGE_BUCKET", "violet-characters"),
		StorageRegion:      os.Getenv("STORAGE_REGION"),
		StorageAccessKey:   os.Getenv("STORAGE_ACCESS_KEY"),
		StorageSecretKey:   os.Getenv("STORAGE_SECRET_KEY"),
		StorageCDNBaseURL:  os.Getenv("STORAGE_CDN_BASE_URL"),

		FFmpegFontFile: getEnv("FFMPEG_FONT_FILE", "/usr/share/fonts/dejavu/DejaVuSans.ttf"),

		CORSAllowedOrigins: getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000"),

		PublicWebBaseURL:    getEnv("PUBLIC_WEB_BASE_URL", "http://localhost:3000"),
		GoogleClientID:      strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret:  strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURL:   strings.TrimSpace(os.Getenv("GOOGLE_REDIRECT_URL")),
		FacebookAppID:       strings.TrimSpace(os.Getenv("FACEBOOK_APP_ID")),
		FacebookAppSecret:   strings.TrimSpace(os.Getenv("FACEBOOK_APP_SECRET")),
		FacebookRedirectURL: strings.TrimSpace(os.Getenv("FACEBOOK_REDIRECT_URL")),
		PasswordSignup:      getEnv("AUTH_PASSWORD_SIGNUP", "true") == "true",
		TurnstileSiteKey:    strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecretKey:  strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),

		TikTokClientKey:          strings.TrimSpace(os.Getenv("TIKTOK_CLIENT_KEY")),
		TikTokClientSecret:       strings.TrimSpace(os.Getenv("TIKTOK_CLIENT_SECRET")),
		TikTokRedirectURL:        strings.TrimSpace(os.Getenv("TIKTOK_REDIRECT_URL")),
		PublicRateLimitPerMinute: getEnvInt("PUBLIC_RATE_LIMIT_PER_MINUTE", 120),
		TrustedProxies:           getEnvList("TRUSTED_PROXIES", "127.0.0.1,::1"),

		RateLimitJobsPerMinute:   getEnvInt("RATE_LIMIT_JOBS_PER_MINUTE", 10),
		MaxConcurrentJobsPerUser: getEnvInt("MAX_CONCURRENT_JOBS_PER_USER", 3),

		DevUserID: getEnv("DEV_USER_ID", "00000000-0000-0000-0000-000000000001"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvList(key, fallback string) []string {
	out := []string{}
	for _, v := range strings.Split(getEnv(key, fallback), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		return ""
	}
	return v
}
