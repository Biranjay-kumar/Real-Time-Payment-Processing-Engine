package main

import (
	"net/http"
	"time"

	authdomain "github.com/biranjay/payment-engine/internal/auth"
	"github.com/biranjay/payment-engine/internal/handler"
	"github.com/biranjay/payment-engine/internal/user"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// SetupRouter creates and configures the HTTP router
func SetupRouter(
	authHandler *handler.AuthHandler,
	paymentHandler *handler.PaymentHandler,
	walletHandler *handler.WalletHandler,
	webhookHandler *handler.WebhookHandler,
	qrHandler *handler.QRHandler,
	jwtManager *authdomain.JWTManager,
) *chi.Mux {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Logger)
	r.Use(middleware.Timeout(30 * time.Second))

	// Public routes
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/register", authHandler.Register)
		r.Post("/login", authHandler.Login)
		r.Post("/refresh", authHandler.RefreshToken)

		// Payment requests (QR) — public read
		r.Get("/payment-requests/{id}", qrHandler.GetPaymentRequest)

		// Authenticated routes
		r.Group(func(r chi.Router) {
			r.Use(jwtManager.Authenticate)

			r.Get("/wallet/balance", walletHandler.GetBalance)

			r.Post("/payments", paymentHandler.CreatePayment)
			r.Get("/payments/{id}", paymentHandler.GetPayment)

			r.Post("/webhooks", webhookHandler.RegisterWebhook)
			r.Get("/webhooks", webhookHandler.ListWebhooks)

			// Merchant/Admin only
			r.Group(func(r chi.Router) {
				r.Use(authdomain.RequireRole(user.RoleMerchant, user.RoleAdmin))
				r.Post("/payment-requests", qrHandler.CreatePaymentRequest)
			})
		})
	})

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	return r
}
