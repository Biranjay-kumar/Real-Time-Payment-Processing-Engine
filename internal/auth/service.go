package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/biranjay/payment-engine/internal/repository"
	"github.com/biranjay/payment-engine/internal/user"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// RegisterRequest holds registration input.
type RegisterRequest struct {
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Password string    `json:"password"`
	Role     user.Role `json:"role"`
}

// LoginRequest holds login credentials.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// AuthResponse is returned on successful login / token refresh.
type AuthResponse struct {
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token"`
	User         *user.User `json:"user"`
}

// Service handles authentication business logic.
type Service struct {
	userRepo    repository.UserRepository
	walletRepo  repository.WalletRepository
	jwtManager  *JWTManager
	refreshRepo refreshTokenRepo
}

// refreshTokenRepo is an internal interface to avoid circular imports.
type refreshTokenRepo interface {
	StoreRefreshToken(ctx context.Context, rt *RefreshToken) error
	GetRefreshTokenByHash(ctx context.Context, hash string) (*RefreshToken, error)
	DeleteRefreshToken(ctx context.Context, hash string) error
}

// NewService creates an auth service.
func NewService(
	userRepo repository.UserRepository,
	walletRepo repository.WalletRepository,
	jwt *JWTManager,
	rtRepo refreshTokenRepo,
) *Service {
	return &Service{
		userRepo:    userRepo,
		walletRepo:  walletRepo,
		jwtManager:  jwt,
		refreshRepo: rtRepo,
	}
}

// Register creates a new user and a wallet, returns tokens.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (*AuthResponse, error) {
	// Validate role.
	if req.Role == "" {
		req.Role = user.RoleUser
	}

	// Check duplicate email.
	existing, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil {
		return nil, fmt.Errorf("check email: %w", err)
	}
	if existing != nil {
		return nil, fmt.Errorf("email already registered")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user := &user.User{
		ID:           uuid.New(),
		Name:         req.Name,
		Email:        req.Email,
		PasswordHash: string(hash),
		Role:         req.Role,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}

	// Create wallet for the new user.
	if _, err := s.walletRepo.CreateForUser(ctx, user.ID); err != nil {
		return nil, fmt.Errorf("create wallet: %w", err)
	}

	return s.issueTokens(ctx, user)
}

// Login validates credentials and issues tokens.
func (s *Service) Login(ctx context.Context, req LoginRequest) (*AuthResponse, error) {
	user, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil || user == nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	return s.issueTokens(ctx, user)
}

// RefreshToken issues a new token pair given a valid refresh token.
func (s *Service) RefreshToken(ctx context.Context, rawToken string) (*AuthResponse, error) {
	hash := hashToken(rawToken)
	rt, err := s.refreshRepo.GetRefreshTokenByHash(ctx, hash)
	if err != nil || rt == nil {
		return nil, fmt.Errorf("invalid refresh token")
	}
	if time.Now().After(rt.ExpiresAt) {
		return nil, fmt.Errorf("refresh token expired")
	}

	// Rotate: delete old, issue new.
	_ = s.refreshRepo.DeleteRefreshToken(ctx, hash)

	user, err := s.userRepo.GetByID(ctx, rt.UserID)
	if err != nil || user == nil {
		return nil, fmt.Errorf("user not found")
	}

	return s.issueTokens(ctx, user)
}

func (s *Service) issueTokens(ctx context.Context, user *user.User) (*AuthResponse, error) {
	accessToken, err := s.jwtManager.GenerateAccessToken(user.ID, user.Role)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	rawRefresh, err := s.jwtManager.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	rt := &RefreshToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: hashToken(rawRefresh),
		ExpiresAt: RefreshTokenExpiry(),
	}
	if err := s.refreshRepo.StoreRefreshToken(ctx, rt); err != nil {
		return nil, fmt.Errorf("store refresh token: %w", err)
	}

	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		User:         user,
	}, nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
