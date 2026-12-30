package main

import (
	"context"
	"errors"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/crons"
	"github.com/ez-gen/ez-gen-api/apps/db"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/handler"
	"github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/claude"
	"github.com/ez-gen/ez-gen-api/apps/services/editorai"
	"github.com/ez-gen/ez-gen-api/apps/services/facebook"
	"github.com/ez-gen/ez-gen-api/apps/services/gemini"
	"github.com/ez-gen/ez-gen-api/apps/services/google"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/seedaudio"
	"github.com/ez-gen/ez-gen-api/apps/services/storage"
	"github.com/ez-gen/ez-gen-api/apps/services/tiktok"
	"github.com/ez-gen/ez-gen-api/apps/services/turnstile"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/ez-gen/ez-gen-api/middlewares"
	"github.com/ez-gen/ez-gen-api/pkgs/configs"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/joho/godotenv"
)

const (
	apiPrefix    = "/api/v1"
	publicPrefix = apiPrefix + "/public"

	maxOutputBytes = 512 << 20
	backfillBatch  = 500
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("no .env file found, using environment variables")
	}

	cfg := configs.Load()
	if len(cfg.JWTSecret) < 32 || cfg.JWTSecret == "replace-with-a-long-random-secret" || cfg.JWTExpiryHours < 1 || cfg.JWTExpiryHours > 168 {
		log.Fatal("JWT_SECRET must be a random secret of at least 32 bytes")
	}

	// ── Database ──────────────────────────────────────────────────────────────
	database, err := db.Connect(cfg.DatabaseURL, cfg.DatabaseMaxOpenConns, cfg.DatabaseMaxIdleConns)
	if err != nil {
		log.Fatalf("database connect: %v", err)
	}

	// ── Repositories ──────────────────────────────────────────────────────────
	tagRepo := repositories.NewTagRepository(database)
	characterRepo := repositories.NewCharacterProfileRepository(database)
	styleRepo := repositories.NewStyleProfileRepository(database)
	sceneRepo := repositories.NewSceneRepository(database)
	jobRepo := repositories.NewJobRepository(database)
	uploadRepo := repositories.NewUploadRepository(database)
	shareRepo := repositories.NewShareRepository(database)
	showcaseRepo := repositories.NewShowcaseRepository(database)
	exportRepo := repositories.NewExportRepository(database)

	// ── External services ─────────────────────────────────────────────────────
	usageRepo := repositories.NewAIUsageRepository(database)
	recordUsage := func(ctx context.Context, event modelark.UsageEvent) error {
		var taskID *string
		if event.ProviderTaskID != "" {
			taskID = &event.ProviderTaskID
		}
		return usageRepo.Record(ctx, &models.AIUsage{ID: event.AttemptID, UserID: event.UserID, JobID: event.JobID, Provider: event.Provider, Model: event.Model, Operation: event.Operation, ProviderTaskID: taskID, Status: event.Status, StartedAt: event.StartedAt, CompletedAt: event.CompletedAt, LatencyMS: event.LatencyMS, InputTokens: event.InputTokens, OutputTokens: event.OutputTokens, TotalTokens: event.TotalTokens, GeneratedImages: event.GeneratedImages, DurationSeconds: event.DurationSeconds})
	}
	// With callbacks on, BytePlus says when a video task is done and polling is only the backup.
	callbackURL, err := modelark.CallbackURL(cfg.ArkCallbackBaseURL, cfg.ArkCallbackToken)
	if err != nil {
		log.Printf("[ark] callbacks off, polling only: %v", err)
	}
	var videoRecheck time.Duration
	if callbackURL != "" {
		videoRecheck = time.Duration(max(cfg.ArkCallbackPollSeconds, 10)) * time.Second
		log.Printf("[ark] callbacks on, backup poll every %s", videoRecheck)
	}
	arkClient := modelark.WithCallback(modelark.NewClientWithUsage(cfg.ArkAPIKey, cfg.ArkBaseURL, recordUsage), callbackURL)
	modelRegistry, err := modelark.NewRegistry(cfg.ArkDefaultModel)
	if err != nil {
		log.Fatalf("ARK_DEFAULT_MODEL: %v", err)
	}
	for id, provider := range modelRegistry.Routes() {
		log.Printf("[ark] model %s -> %s", id, provider)
	}

	if cfg.StorageProvider != "supabase" {
		log.Fatalf("storage: STORAGE_PROVIDER=%q is not supported (use supabase)", cfg.StorageProvider)
	}
	legacyStorage, err := storage.NewSupabaseClient(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey, cfg.StorageBucket, nil)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	imageStorage, err := storage.NewSupabaseClient(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey, cfg.StorageImageBucket, nil)
	if err != nil {
		log.Fatal("storage: character image bucket configuration is required")
	}
	storageClient := storage.NewBucketRouter(legacyStorage, imageStorage)
	mediaFetcher := storage.NewHTTPFetcher(nil, storage.ProviderHostSuffixes, maxOutputBytes)

	// ── Facades ───────────────────────────────────────────────────────────────
	dnaFacade := facade.NewDNAFacade(tagRepo, characterRepo, styleRepo, sceneRepo, jobRepo, storageClient)
	jobFacade := facade.NewJobFacade(
		jobRepo, uploadRepo, characterRepo, styleRepo, sceneRepo, tagRepo,
		arkClient, modelRegistry, storageClient, mediaFetcher, cfg.MaxConcurrentJobsPerUser,
	)

	shareFacade := facade.NewShareFacade(shareRepo, jobRepo, storageClient, cfg.PublicWebBaseURL)

	videoProcessor := videoprocessing.NewFFmpegProcessor(cfg.FFmpegFontFile)
	exportFacade := facade.NewExportFacade(exportRepo, jobRepo, uploadRepo, sceneRepo, storageClient, videoProcessor)
	uploadFacade := facade.NewUploadFacade(uploadRepo, storageClient)

	// ── AI point charging (shared wallet with Director/Film) ──────────────────
	if cfg.AIPointsEnabled {
		facade.ConfigurePoints(repositories.NewPointWallet(database), facade.PointPrices{
			ChatMessage:    cfg.AIChatMessagePoints,
			Video:          cfg.AIVideoPoints,
			VideoDraft:     cfg.AIVideoDraftPoints,
			VideoEdit:      cfg.AIVideoEditPoints,
			VideoEditDraft: cfg.AIVideoEditDraftPoints,
			Image:          cfg.AIImagePoints,
			StoryAnalysis:  cfg.AIStoryAnalysisPoints,
			EditorAnalysis: cfg.AIEditorAnalysisPoints,
			EditorEdit:     cfg.AIEditorEditPoints,
			Voice:          cfg.AIVoicePoints,
			TextSuggestion: cfg.AITextSuggestionPoints,
		})
	}

	// ── HTTP application ──────────────────────────────────────────────────────
	app := fiber.New(fiber.Config{
		DisablePreParseMultipartForm: true,
		AppName:                      "VIOLET STUDIO API",
		BodyLimit:                    55 << 20, // Existing upload contract allows 50 MiB audio plus multipart overhead.
		ReadTimeout:                  60 * time.Second,
		WriteTimeout:                 150 * time.Second,
		// c.IP() (and every per-IP limiter) uses the visitor address the web server forwards,
		// accepted only from TRUSTED_PROXIES; other callers are keyed by their own address.
		ProxyHeader:             "X-Client-IP",
		EnableTrustedProxyCheck: true,
		TrustedProxies:          cfg.TrustedProxies,
		EnableIPValidation:      true,
		// Never forward framework error details to the client.
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			var fe *fiber.Error
			if errors.As(err, &fe) {
				switch fe.Code {
				case fiber.StatusRequestEntityTooLarge:
					return utils.Error(c, fiber.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "file exceeds size limit", nil)
				case fiber.StatusNotFound:
					return utils.Error(c, fiber.StatusNotFound, "NOT_FOUND", "Resource not found", nil)
				case fiber.StatusMethodNotAllowed:
					return utils.Error(c, fiber.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil)
				}
			}
			return utils.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred", nil)
		},
	})

	// ── Global middleware ─────────────────────────────────────────────────────
	app.Use(middlewares.RequestID())
	app.Use(recover.New())
	if callbackURL != "" {
		// Before the logger: the path holds the callback token.
		handler.NewVideoCallbackHandler(facade.NewVideoCallbackFacade(repositories.NewVideoTaskRepository(database)), cfg.ArkCallbackToken).Register(app, modelark.CallbackPath)
	}
	app.Use(logger.New(logger.Config{
		Format: "[${time}] ${method} ${path} ${status} ${latency} rid=${locals:requestID}\n",
	}))
	app.Use(cors.New(cors.Config{
		AllowOrigins: cfg.CORSAllowedOrigins,
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Origin, Content-Type, Authorization, X-Request-ID",
		MaxAge:       86400,
	}))

	// ── Health ────────────────────────────────────────────────────────────────
	app.Get("/health", func(c *fiber.Ctx) error {
		return utils.Success(c, fiber.StatusOK, fiber.Map{"status": "ok"})
	})

	// ── Public API (/api/v1/public) — no auth, rate limited per client IP ───────
	shareHandler := handler.NewShareHandler(shareFacade)
	publicV1 := app.Group(publicPrefix, limiter.New(limiter.Config{
		Max:        cfg.PublicRateLimitPerMinute,
		Expiration: time.Minute,
		LimitReached: func(c *fiber.Ctx) error {
			return utils.Error(c, fiber.StatusTooManyRequests, "RATE_LIMITED", "Too many requests", nil)
		},
	}))
	shareHandler.RegisterPublicRoutes(publicV1)
	showcaseFacade := facade.NewShowcaseFacade(showcaseRepo, storageClient)
	facade.WithShowcasePosters(showcaseFacade, storageClient, func(c context.Context, u string) ([]byte, string, error) { return storage.FetchVideo(c, u, 300<<20) }, videoProcessor.ExtractPoster)
	// Fill the list (and start missing covers) before the first visitor asks for it.
	go func() {
		if _, e := showcaseFacade.List(context.Background()); e != nil {
			log.Printf("[showcase] warm up: %v", e)
		}
	}()
	handler.NewShowcaseHandler(showcaseFacade).RegisterPublicRoutes(publicV1)

	// ── API v1 (/api/v1) ──────────────────────────────────────────────────────
	// Public routes above are registered first, so they answer before JWTAuth runs.
	// Local-account JWT authentication is required for all owned resources.
	studioRepo := repositories.NewStudioRepository(database)
	imageEnabled := cfg.ArkImageAPIKey != "" && cfg.ArkImageModel != ""
	imageModel := ""
	if imageEnabled {
		imageModel = cfg.ArkImageModel
	}
	studioFacade := facade.NewStudioFacade(studioRepo, jobRepo, uploadRepo, storageClient, cfg.JWTSecret, time.Duration(cfg.JWTExpiryHours)*time.Hour, imageModel, cfg.MaxConcurrentJobsPerUser).WithReferenceAnalysisModel(cfg.ArkReferenceAnalysisModel).
		WithGoogle(google.New(google.Config{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret, RedirectURL: cfg.GoogleRedirectURL}), cfg.PasswordSignup).
		WithFacebook(facebook.New(facebook.Config{AppID: cfg.FacebookAppID, AppSecret: cfg.FacebookAppSecret, RedirectURL: cfg.FacebookRedirectURL}))
	humanCheck := turnstile.New(turnstile.Config{SiteKey: cfg.TurnstileSiteKey, SecretKey: cfg.TurnstileSecretKey})
	if humanCheck.Configured() {
		studioFacade.WithTurnstile(humanCheck.SiteKey())
	}
	studioHandler := handler.NewStudioHandler(studioFacade, cfg.RateLimitJobsPerMinute).WithHumanCheck(humanCheck)
	studioHandler.RegisterAuth(app.Group(apiPrefix))
	apiV1 := app.Group(apiPrefix, middlewares.JWTAuth(cfg.JWTSecret, studioFacade.SessionValid))
	studioHandler.RegisterRoutes(apiV1)
	facade.ConfigureJobPipeline(jobFacade, studioRepo)
	pipelineRepo := repositories.NewPipelineRepository(database, cfg.MaxConcurrentJobsPerUser)
	pipelineFacade := facade.NewPipelineFacade(pipelineRepo, studioFacade, jobFacade, jobRepo, studioRepo, uploadRepo, modelRegistry, storageClient, cfg.ArkAPIKey != "")
	subjectClassifier := subjectClassifier(cfg)
	studioFacade.WithSubjectClassifier(subjectClassifier)
	pipelineFacade.WithSubjectClassifier(subjectClassifier)
	handler.NewPipelineHandler(pipelineFacade, cfg.RateLimitJobsPerMinute).RegisterRoutes(apiV1)
	productionRepo := repositories.NewProductionRepository(database)
	productionFacade := facade.NewProductionFacade(productionRepo, sceneRepo, jobRepo, uploadRepo, dnaFacade, jobFacade, modelRegistry, cfg.ArkAPIKey != "")
	facade.ConfigureDNAProduction(dnaFacade, productionFacade)
	facade.ConfigureJobProduction(jobFacade, productionFacade)
	facade.ConfigureExportProduction(exportFacade, productionRepo)
	productionFacade.ConfigureProcessor(videoProcessor)
	handler.NewProductionHandler(productionFacade).RegisterRoutes(apiV1)
	voiceClient := seedaudio.New(cfg.VoiceAPIKey, cfg.VoiceBaseURL)
	videoEditorFacade := facade.NewVideoEditorFacade(repositories.NewVideoEditorRepository(database), storageClient, videoProcessor).WithMaxSourceBytes(cfg.EditorMaxSourceMB << 20).WithVoice(voiceClient)
	handler.NewVideoEditorHandler(videoEditorFacade).RegisterRoutes(apiV1)
	// Voice menu (/api/v1/voice): text-to-speech with seed-audio-1.0 and a saved history.
	voiceFacade := facade.NewVoiceFacade(repositories.NewVoiceRepository(database), storageClient, voiceClient).WithSounds(repositories.NewSoundRepository(database))
	handler.NewVoiceHandler(voiceFacade, 10).RegisterRoutes(apiV1)
	// Characters (library assets, film elements) can be bound to a Voice-menu voice.
	studioFacade.WithCharacterVoices(voiceFacade)
	// สร้างวิดีโอ dialogue can be dubbed with a Voice-menu voice, the same way films dub.
	pipelineFacade.WithVoice(facade.PipelineVoiceOptions{Voices: voiceFacade, Processor: videoProcessor,
		FetchVideo: func(c context.Context, u string) ([]byte, string, error) { return storage.FetchVideo(c, u, 300<<20) },
		FetchAudio: func(c context.Context, u string) ([]byte, string, error) {
			return storage.FetchAudio(c, u, facade.FilmMusicMaxBytes)
		}})
	editorTranscriber := editorai.SelectTranscriber(cfg.EditorASRProvider, &editorai.LocalASR{Python: cfg.WhisperPython, Runner: cfg.WhisperRunner, Model: cfg.WhisperModelPath, Version: cfg.WhisperModelVersion, Device: cfg.WhisperDevice, Compute: cfg.WhisperComputeType, Language: cfg.WhisperLanguage}, &editorai.TyphoonASR{Python: cfg.TyphoonPython, Runner: cfg.TyphoonRunner, Model: cfg.TyphoonModelPath, Version: cfg.TyphoonModelVersion}, editorai.NewGeminiASR(cfg.GeminiAPIKey, cfg.ASRGeminiModel, cfg.ASRGeminiVersion))
	editorAIFacade := facade.NewVideoEditorAIFacade(repositories.NewVideoEditorAIRepository(database), videoEditorFacade, editorAIProvider(cfg), editorTranscriber, facade.EditorAIOptions{Enabled: cfg.EditorAIEnabled})
	handler.NewVideoEditorAIHandler(editorAIFacade).RegisterRoutes(apiV1)
	chatCaller := editorai.SelectToolCaller(cfg.EditorAIChatProvider, editorai.NewGemini(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiModelVersion), editorai.NewClaude(cfg.AnthropicAPIKey, cfg.ClaudeModel))
	// EDITOR_AI_CHAT_MODELS lets the user pick a model per message; without it the single
	// provider above is the only choice. That provider stays the default when listed.
	chatCallers := editorai.ParseChatModels(cfg.EditorAIChatModels, cfg.GeminiAPIKey, cfg.GeminiModelVersion, cfg.AnthropicAPIKey)
	handler.NewVideoEditorAIChatHandler(facade.NewVideoEditorAIChatFacade(editorAIFacade, repositories.NewVideoEditorAIChatRepository(database), chatCallers, chatCaller, cfg.EditorAIChatEnabled)).RegisterRoutes(apiV1)
	storyFacade := facade.NewStoryFlowFacade(repositories.NewStoryFlowRepository(database, cfg.MaxConcurrentJobsPerUser), studioRepo, modelRegistry, modelark.NewImageClient(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel), modelark.NewStoryFlowAnalyzer(cfg.ArkStoryAnalysisAPIKey, cfg.ArkStoryAnalysisBaseURL), modelark.NewClient(cfg.ArkAPIKey, cfg.ArkBaseURL), storageClient, mediaFetcher, videoProcessor, facade.StoryFlowOptions{AnalysisModel: cfg.ArkStoryAnalysisModel, ImageModel: imageModel, Enabled: cfg.ArkAPIKey != "" && cfg.ArkStoryAnalysisAPIKey != "", ExportAvailable: productionFacade.Capabilities().Export.Available})
	handler.NewStoryFlowHandler(storyFacade, cfg.RateLimitJobsPerMinute).RegisterRoutes(apiV1)
	directorAnalyzer, directorAnalysisModel, directorStoryReady := directorStoryPlanner(cfg)
	directorFacade := facade.NewDirectorFacade(repositories.NewDirectorRepository(database, cfg.MaxConcurrentJobsPerUser).SetMaxParallel(cfg.DirectorProjectParallel), studioRepo, storageClient, directorAnalyzer, modelark.NewImageClient(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel), modelRegistry, modelark.WithCallback(modelark.NewClient(cfg.ArkAPIKey, cfg.ArkBaseURL), callbackURL), mediaFetcher, facade.DirectorOptions{Enabled: imageEnabled && directorStoryReady, AnalysisModel: directorAnalysisModel, ImageModel: imageModel, StoryPoints: cfg.DirectorStoryPoints, ImagePoints: cfg.DirectorImagePoints, VideoPoints: cfg.DirectorVideoPoints, DraftPoints: cfg.DirectorDraftPoints, MaxImageReferences: cfg.DirectorImageRefs, VideoHumanFaceMode: cfg.DirectorFaceMode, VideoRecheck: videoRecheck, SampleBaseURL: cfg.DirectorSampleBaseURL, VideoEnabled: cfg.ArkAPIKey != "", ReferenceCheck: storage.Reachable, LookDescriber: directorLookDescriber(directorAnalyzer), Processor: videoProcessor, VideoFetch: func(c context.Context, u string) ([]byte, string, error) { return storage.FetchVideo(c, u, 300<<20) }, ImageFetch: func(c context.Context, u string) ([]byte, string, error) { return storage.FetchImage(c, u, 7<<20) }})
	handler.NewDirectorHandler(directorFacade, cfg.RateLimitJobsPerMinute).RegisterRoutes(apiV1)
	// Admin-set art-style pictures (admin Home menu) replace the default samples in capabilities.
	var styleImages modelark.ImageGenerator
	if imageEnabled {
		styleImages = modelark.NewImageClient(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel)
	}
	styleSampleFacade := facade.NewStyleSampleFacade(repositories.NewStyleSampleRepository(database), storageClient, styleImages)
	directorFacade.WithStyleSamples(styleSampleFacade.URLs)
	// ภาพยนตร์ (film menu): separate tables, routes and worker; shares the point wallet and prices.
	translator, translateModel := filmTranslator(cfg)
	filmFacade := facade.NewFilmFacade(repositories.NewFilmRepository(database), storageClient, modelark.NewImageClient(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel), modelark.WithCallback(modelark.NewClient(cfg.ArkAPIKey, cfg.ArkBaseURL), callbackURL), mediaFetcher, facade.FilmOptions{Enabled: imageEnabled, ImageModel: imageModel, FaceDescriber: directorLookDescriber(directorAnalyzer), ImageFetch: func(c context.Context, u string) ([]byte, string, error) { return storage.FetchImage(c, u, 7<<20) }, FaceRecipe: cfg.FilmFaceRecipe, VideoHumanFaceMode: cfg.FilmFaceMode, VideoRecheck: videoRecheck, ImagePoints: cfg.DirectorImagePoints, VideoPoints: cfg.DirectorVideoPoints, DraftPoints: cfg.DirectorDraftPoints, VideoEnabled: cfg.ArkAPIKey != "", ReferenceCheck: storage.Reachable, Processor: videoProcessor, Analyzer: directorAnalyzer, AnalysisModel: directorAnalysisModel, PlanPoints: cfg.DirectorStoryPoints, DirectorAgent: cfg.FilmDirectorAgent, DirectorAudit: cfg.FilmDirectorAudit, Translator: translator, TranslateModel: translateModel, VoiceFirst: true, Master: videoprocessing.MasterAudio, VideoFetch: func(c context.Context, u string) ([]byte, string, error) { return storage.FetchVideo(c, u, 300<<20) }, MusicFetch: func(c context.Context, u string) ([]byte, string, error) {
		return storage.FetchAudio(c, u, facade.FilmMusicMaxBytes)
	}})
	filmFacade.WithCharacterVoices(voiceFacade)
	// Film skills: an episode applies the Skills-menu film skills it chose to every plan.
	libraryRepo := repositories.NewLibraryRepository(database)
	filmFacade.WithSkills(libraryRepo.FindSkill)
	filmFacade.WithSounds(repositories.NewSoundRepository(database).FindSound)
	handler.NewFilmHandler(filmFacade, cfg.RateLimitJobsPerMinute).RegisterRoutes(apiV1)

	// Jobs
	jobHandler := handler.NewJobHandler(jobFacade)
	jobHandler.RegisterRoutes(apiV1)
	shareHandler.RegisterRoutes(apiV1)

	// Uploads
	uploadHandler := handler.NewUploadHandler(uploadFacade)
	uploadHandler.RegisterRoutes(apiV1)

	// Storyboard exports
	exportHandler := handler.NewExportHandler(exportFacade)
	exportHandler.RegisterRoutes(apiV1)

	// VIOLET DNA (/api/v1/dna)
	dnaGroup := apiV1.Group("/dna")
	dnaHandler := handler.NewDNAHandler(dnaFacade)
	dnaHandler.RegisterRoutes(dnaGroup)
	jobHandler.RegisterSceneRoutes(dnaGroup)

	// Prompt library (/api/v1/prompts) and Skills (/api/v1/skills) menus
	handler.NewLibraryHandler(facade.NewLibraryFacade(libraryRepo)).RegisterRoutes(apiV1)

	// Marketplace menu (/api/v1/marketplace). Manual phase: posts and sales are logged by the user,
	// no platform API is called. AI suggestions reuse the Director story planner's text model.
	marketplaceOptions := facade.MarketplaceOptions{}
	if directorStoryReady {
		marketplaceOptions = facade.MarketplaceOptions{Analyzer: directorAnalyzer, AnalysisModel: directorAnalysisModel}
	}
	if cfg.ArkAPIKey != "" {
		// Promo clips are ordinary video jobs made from the product's own photos.
		marketplaceOptions.Jobs = jobFacade
	}
	// Promo voice-overs are spoken like สร้างวิดีโอ dialogue: a Voice-menu voice (seed-audio) sample.
	marketplaceOptions.Voice = facade.MarketplaceVoiceOptions{Voices: voiceFacade, Storage: storageClient}
	marketplaceOptions.Media = storageClient
	marketplaceRepo := repositories.NewMarketplaceRepository(database)
	handler.NewMarketplaceHandler(facade.NewMarketplaceFacade(marketplaceRepo, uploadRepo, storageClient, marketplaceOptions), 6).RegisterRoutes(apiV1)

	// Send to TikTok (/api/v1/marketplace/tiktok, /contents/:id/tiktok): Login Kit + Content Posting
	// API. Clips go to the creator's TikTok inbox as drafts. Off when TIKTOK_* is not set.
	tiktokClient := tiktok.New(tiktok.Config{ClientKey: cfg.TikTokClientKey, ClientSecret: cfg.TikTokClientSecret, RedirectURL: cfg.TikTokRedirectURL})
	if !tiktokClient.Configured() {
		log.Println("[tiktok] posting disabled: TIKTOK_CLIENT_KEY, TIKTOK_CLIENT_SECRET or TIKTOK_REDIRECT_URL is empty")
	}
	handler.NewTikTokHandler(facade.NewTikTokFacade(tiktokClient, repositories.NewTikTokRepository(database), marketplaceRepo, marketplaceOptions.Jobs, cfg.JWTSecret)).RegisterRoutes(apiV1)

	// What changed, for every open studio page (/api/v1/events): replaces their polling.
	userEvents := facade.NewUserEvents(repositories.NewUserEventRepository(database))
	if err := repositories.OnWrite(database, userEvents.Wake); err != nil {
		log.Printf("[events] writes are not followed, checking on a timer only: %v", err)
	}
	handler.NewUserEventsHandler(userEvents).RegisterRoutes(apiV1)

	// Dashboard and cross-menu work library (/api/v1/overview): read-only counts and finished work.
	overviewRepo := repositories.NewOverviewRepository(database)
	handler.NewOverviewHandler(facade.NewOverviewFacade(overviewRepo, storageClient)).RegisterRoutes(apiV1)

	// Landing page curation for admins (/api/v1/admin/showcase): the role is read from users.role.
	handler.NewShowcaseAdminHandler(facade.NewShowcaseAdminFacade(repositories.NewShowcaseAdminRepository(database), studioRepo, storageClient, showcaseFacade, overviewRepo.FilmEpisodes), styleSampleFacade).RegisterRoutes(apiV1)

	// ── Background workers ────────────────────────────────────────────────────
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go userEvents.Run(ctx)
	go crons.NewVideoEditorWorker(videoEditorFacade, 2*time.Second).Start(ctx)
	go crons.NewVideoEditorAIWorker(editorAIFacade, 2*time.Second).Start(ctx)
	if imageEnabled {
		imageWorker := crons.NewImageWorker(studioRepo, uploadRepo, modelark.NewImageClientWithUsage(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel, recordUsage), storageClient).WithReferenceAnalyzer(modelark.NewReferenceAnalyzerWithUsage(cfg.ArkReferenceAnalysisAPIKey, cfg.ArkReferenceAnalysisBaseURL, recordUsage))
		go imageWorker.Start(ctx)
	}

	pollInterval := time.Duration(cfg.ArkPollIntervalSeconds) * time.Second
	go crons.NewPipelineWorker(pipelineFacade).Start(ctx)
	go crons.NewStoryFlowWorker(storyFacade).Start(ctx)
	go crons.NewDirectorWorker(directorFacade, cfg.DirectorWorkers).Start(ctx)
	if cfg.FilmWorkers > 0 {
		go crons.NewFilmWorker(filmFacade, cfg.FilmWorkers).Start(ctx)
	} else {
		log.Printf("film: worker off (FILM_WORKERS=0); another process runs film jobs")
	}
	// Scratch dir for ffmpeg and provider downloads; must exist before any worker runs.
	if err := utils.EnsureTempDir(); err != nil {
		log.Printf("[tmp] cannot create %s: %v", os.TempDir(), err)
	}
	go utils.KeepTempDir(ctx, 30*time.Second)

	poller := crons.NewJobPoller(jobRepo, jobFacade, pollInterval, 20).WithRecheck(videoRecheck)
	go poller.Start(ctx)

	exportWorker := crons.NewExportWorker(exportRepo, exportFacade, 10*time.Second, 5)
	go exportWorker.Start(ctx)

	go func() {
		n, err := jobFacade.BackfillOutputs(ctx, backfillBatch)
		if err != nil {
			log.Printf("[storage] backfill: %v", err)
			return
		}
		log.Printf("[storage] backfill stored %d job output(s)", n)
	}()

	// ── Graceful shutdown ─────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		port := cfg.Port
		log.Printf("VIOLET STUDIO API listening on :%s", port)
		if err := app.Listen(":" + port); err != nil {
			log.Printf("server error: %v", err)
		}
	}()

	<-quit
	cancel() // stop background workers
	userEvents.Close()
	filmFacade.CloseEvents()
	log.Println("shutting down…")
	if err := app.ShutdownWithTimeout(10 * time.Second); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}

// subjectClassifier reads "auto" character descriptions (image menu, สร้างวิดีโอ) with Gemini as
// human, animal or creature; without a Gemini key, or SUBJECT_CLASSIFY_MODEL=off, keywords decide.
func subjectClassifier(cfg *configs.Config) *facade.SubjectClassifier {
	if cfg.GeminiAPIKey == "" || strings.EqualFold(cfg.SubjectClassifyModel, "off") {
		log.Printf("subject classify: off, keywords only")
		return nil
	}
	log.Printf("subject classify: provider=gemini model=%s", cfg.SubjectClassifyModel)
	return facade.NewSubjectClassifier(gemini.NewStoryAnalyzer(cfg.GeminiAPIKey), cfg.SubjectClassifyModel)
}

// filmTranslator is the film studio's Thai/English translator: FILM_TRANSLATE_PROVIDER picks Gemini
// or Claude on its own; empty leaves it to the story planner (nil analyzer).
func filmTranslator(cfg *configs.Config) (modelark.StoryFlowAnalyzer, string) {
	model := cfg.FilmTranslateModel
	switch cfg.FilmTranslateProvider {
	case "gemini":
		if model == "" {
			model = cfg.GeminiModel
		}
		log.Printf("film: translate provider=gemini model=%s", model)
		return gemini.NewStoryAnalyzer(cfg.GeminiAPIKey), model
	case "claude":
		if model == "" {
			model = cfg.ClaudeModel
		}
		log.Printf("film: translate provider=claude model=%s", model)
		return claude.NewStoryAnalyzer(cfg.AnthropicAPIKey), model
	}
	return nil, model
}

// The story planner (Director, Film, Marketplace) is DIRECTOR_STORY_PROVIDER: claude (CLAUDE_MODEL),
// gemini (GEMINI_MODEL) or modelark. Blank picks gemini when no ModelArk text model is configured
// but a Gemini key is, so a development environment can plan stories without an Ark text endpoint.
func directorStoryPlanner(cfg *configs.Config) (modelark.StoryFlowAnalyzer, string, bool) {
	provider := cfg.DirectorStoryProvider
	if provider == "" && cfg.ArkStoryAnalysisModel == "" && cfg.GeminiAPIKey != "" {
		provider = "gemini"
	}
	pick := func(model string) string {
		if cfg.DirectorStoryModel != "" {
			return cfg.DirectorStoryModel
		}
		return model
	}
	if provider == "claude" {
		model := pick(cfg.ClaudeModel)
		log.Printf("director: story planner provider=claude model=%s", model)
		return claude.NewStoryAnalyzer(cfg.AnthropicAPIKey), model, cfg.AnthropicAPIKey != "" && model != ""
	}
	if provider == "gemini" {
		model := pick(cfg.GeminiModel)
		log.Printf("director: story planner provider=gemini model=%s", model)
		return gemini.NewStoryAnalyzer(cfg.GeminiAPIKey), model, cfg.GeminiAPIKey != "" && model != ""
	}
	log.Printf("director: story planner provider=modelark model=%s", cfg.ArkStoryAnalysisModel)
	return modelark.NewStoryFlowAnalyzer(cfg.ArkStoryAnalysisAPIKey, cfg.ArkStoryAnalysisBaseURL), cfg.ArkStoryAnalysisModel, cfg.ArkStoryAnalysisAPIKey != "" && cfg.ArkStoryAnalysisModel != ""
}

// The Claude and Gemini planners can read images; with the ModelArk text planner, looks fall back to library text.
func directorLookDescriber(a modelark.StoryFlowAnalyzer) facade.DirectorLookDescriber {
	if d, ok := a.(facade.DirectorLookDescriber); ok {
		return d
	}
	return nil
}

// editorAIProvider runs the AI editor's analysis and auto-edit with EDITOR_AI_PROVIDER.
func editorAIProvider(cfg *configs.Config) editorai.Provider {
	if cfg.EditorAIProvider == "claude" {
		log.Printf("editor ai: provider=claude model=%s", cfg.ClaudeModel)
		return editorai.NewClaude(cfg.AnthropicAPIKey, cfg.ClaudeModel)
	}
	return editorai.NewGemini(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiModelVersion)
}
