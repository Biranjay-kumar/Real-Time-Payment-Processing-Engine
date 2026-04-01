package wallet

import (
	"time"

	"github.com/google/uuid"
)

// Wallet represents the balance account linked to a user.
type Wallet struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Balance   float64   `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}
