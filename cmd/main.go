package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	authdomain "github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/cache"
	"github.com/biranjay/payment-engine/internal/handler"
	"github.com/biranjay/payment-engine/internal/ratelimiter"
	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/biranjay/payment-engine/internal/service"
	webhookpkg "github.com/biranjay/payment-engine/internal/webhook"
	"github.com/biranjay/payment-engine/internal/worker"
	pkglogger "github.com/biranjay/payment-engine/pkg/logger"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

func main() {
	// Load configuration
	cfg := LoadConfig()

	// Initialize logger
	log := pkglogger.Get()
	defer pkglogger.Sync()

	// Setup signal handling
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Setup database
	db, err := SetupDatabase(ctx, cfg.Database, log)
	if err != nil {
		log.Fatal("connect postgres", zap.Error(err))
	}
	defer db.Close()

	// Setup Redis
	redisClient, err := SetupRedis(ctx, cfg.Redis, log)
	if err != nil {
		log.Fatal("connect redis", zap.Error(err))
	}

	// Initialize repositories
	repos := initializeRepositories(db)

	// Initialize cache
	cacheLayer := initializeCache(redisClient, log)

	// Initialize services
	services := initializeServices(repos, cacheLayer, cfg, redisClient)

	// Initialize handlers
	handlers := initializeHandlers(services, repos, cfg.Auth)

	// Setup router
	router := SetupRouter(
		handlers.Auth,
		handlers.Payment,
		handlers.Wallet,
		handlers.Webhook,
		handlers.QR,
		services.Auth.JWTManager,
	)

	// Initialize workers
	initializeWorkers(ctx, services, repos, cfg, redisClient, log)

	// Start HTTP server
	startServer(ctx, cfg.Server, router, log)
}

// RepositoryContainer holds all repositories
type RepositoryContainer struct {
	User         repository.UserRepository
	Wallet       repository.WalletRepository
	Payment      repository.PaymentRepository
	Idempotency  repository.IdempotencyRepository
	Webhook      repository.WebhookRepository
	PaymentReq   repository.PaymentRequestRepository
	RefreshToken RefreshTokenRepo
}

// RefreshTokenRepo interface for refresh token operations
type RefreshTokenRepo interface {
	StoreRefreshToken(ctx context.Context, rt *authdomain.RefreshToken) error
	GetRefreshTokenByHash(ctx context.Context, hash string) (*authdomain.RefreshToken, error)
	DeleteRefreshToken(ctx context.Context, hash string) error
}

// ServiceContainer holds all services
type ServiceContainer struct {
	Auth      *AuthServices
	Payment   *service.PaymentService
	Wallet    *service.WalletService
	RateLimit ratelimiter.RateLimiter
}

// AuthServices holds auth-related services
type AuthServices struct {
	Service    *authdomain.Service
	JWTManager *authdomain.JWTManager
}

// HandlerContainer holds all handlers
type HandlerContainer struct {
	Auth    *handler.AuthHandler
	Payment *handler.PaymentHandler
	Wallet  *handler.WalletHandler
	Webhook *handler.WebhookHandler
	QR      *handler.QRHandler
}

func initializeRepositories(db *pgxpool.Pool) *RepositoryContainer {
	return &RepositoryContainer{
		User:         repository.NewUserRepository(db),
		Wallet:       repository.NewWalletRepository(db),
		Payment:      repository.NewPaymentRepository(db),
		Idempotency:  repository.NewIdempotencyRepository(db),
		Webhook:      repository.NewWebhookRepository(db),
		PaymentReq:   repository.NewPaymentRequestRepository(db),
		RefreshToken: authdomain.NewRefreshTokenRepository(db),
	}
}

func initializeCache(redisClient *redis.Client, log *zap.Logger) *cache.TwoLayerCache {
	lruSize := 1000
	lruCache, err := cache.NewLRUCache(lruSize)
	if err != nil {
		log.Fatal("init lru cache", zap.Error(err))
	}
	redisCache := cache.NewRedisCache(redisClient, 5*time.Minute)
	return cache.NewTwoLayerCache(lruCache, redisCache)
}

func initializeServices(repos *RepositoryContainer, cacheLayer *cache.TwoLayerCache, cfg *Config, redisClient *redis.Client) *ServiceContainer {
	jwtManager := authdomain.NewJWTManager(cfg.Auth.JWTSecret)
	authService := authdomain.NewService(repos.User, repos.Wallet, jwtManager, repos.RefreshToken)

	return &ServiceContainer{
		Auth: &AuthServices{
			Service:    authService,
			JWTManager: jwtManager,
		},
		Payment:   service.NewPaymentService(repos.Payment, repos.Idempotency, redisClient),
		Wallet:    service.NewWalletService(repos.Wallet, cacheLayer),
		RateLimit: ratelimiter.NewRedisRateLimiter(redisClient, cfg.RateLimit.Limit, cfg.RateLimit.Window),
	}
}

func initializeHandlers(services *ServiceContainer, repos *RepositoryContainer, authCfg AuthConfig) *HandlerContainer {
	return &HandlerContainer{
		Auth:    handler.NewAuthHandler(services.Auth.Service),
		Payment: handler.NewPaymentHandler(services.Payment, services.RateLimit),
		Wallet:  handler.NewWalletHandler(services.Wallet),
		Webhook: handler.NewWebhookHandler(repos.Webhook),
		QR:      handler.NewQRHandler(repos.PaymentReq),
	}
}

func initializeWorkers(ctx context.Context, services *ServiceContainer, repos *RepositoryContainer, cfg *Config, redisClient *redis.Client, log *zap.Logger) {
	dispatcher := webhookpkg.NewDispatcher(repos.Webhook, log)
	retryWorker := webhookpkg.NewRetryWorker(repos.Webhook, log)

	paymentWorker := worker.NewPaymentWorker(
		redisClient, repos.Payment, repos.Wallet,
		services.Wallet, dispatcher, log,
	)
	pool := worker.NewPool(paymentWorker, cfg.Worker.Concurrency, log)

	// Start worker pool in background
	go pool.Start(ctx)

	// Start webhook retry worker in background
	go retryWorker.Run(ctx)
}

func startServer(ctx context.Context, cfg ServerConfig, router *chi.Mux, log *zap.Logger) {
	srv := &http.Server{
		Addr:         cfg.Addr,
		Handler:      router,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	go func() {
		log.Info("server starting", zap.String("addr", cfg.Addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("server error", zap.Error(err))
		}
	}()

	// Graceful shutdown
	<-ctx.Done()
	log.Info("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown error", zap.Error(err))
	}

	log.Info("server stopped cleanly")
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
