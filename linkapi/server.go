package linkapi

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"csmetrics-discord/database"
)

type redeemRequest struct {
	CodeHash string `json:"code_hash"`
	SteamID  string `json:"steam_id"`
}

type response struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type LinkNotifier func(
	ctx context.Context,
	discordUserID string,
	guildID string,
) error

func NewServer(addr string, notifier LinkNotifier) *http.Server {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/private/links/redeem", func(w http.ResponseWriter, r *http.Request) {
		redeemLinkHandler(w, r, notifier)
	})

	return &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func redeemLinkHandler(w http.ResponseWriter, r *http.Request, notifier LinkNotifier) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, response{
			Error: "Method not allowed",
		})
		return
	}

	expectedToken := os.Getenv("DISCORD_LINK_API_TOKEN")
	if expectedToken == "" {
		writeJSON(w, http.StatusInternalServerError, response{
			Error: "API unavailable",
		})
		return
	}

	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		writeJSON(w, http.StatusUnauthorized, response{
			Error: "Unauthorized",
		})
		return
	}

	token := strings.TrimPrefix(authHeader, "Bearer ")
	if subtle.ConstantTimeCompare(
		[]byte(token),
		[]byte(expectedToken),
	) != 1 {
		writeJSON(w, http.StatusUnauthorized, response{
			Error: "Unauthorized",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var req redeemRequest
	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Invalid request",
		})
		return
	}

	// Reject additional JSON values after the first object.
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Invalid request",
		})
		return
	}

	if len(req.CodeHash) != 64 {
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Invalid linking code",
		})
		return
	}

	if _, err := hex.DecodeString(req.CodeHash); err != nil {
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Invalid linking code",
		})
		return
	}

	if len(req.SteamID) != 17 {
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Invalid Steam ID",
		})
		return
	}

	ctx := r.Context()
	discordUserID, guildID, err := database.RedeemPendingLink(
		ctx,
		req.CodeHash,
		req.SteamID,
	)

	switch {
	case errors.Is(err, database.ErrInvalidLinkCode):
		writeJSON(w, http.StatusBadRequest, response{
			Error: "Linking code is invalid or expired",
		})

	case errors.Is(err, database.ErrSteamAccountOwned):
		writeJSON(w, http.StatusConflict, response{
			Error: "This Steam account is already linked to another Discord user",
		})

	case err != nil:
		writeJSON(w, http.StatusInternalServerError, response{
			Error: "Failed to link Steam account",
		})

	default:
		if notifier != nil {
			notifyCtx, cancel := context.WithTimeout(
				context.Background(),
				10*time.Second,
			)
			defer cancel()

			if err := notifier(notifyCtx, discordUserID, guildID); err != nil {
				log.Printf(
					"Failed to send Discord link confirmation to %s: %v",
					discordUserID,
					err,
				)
			}
		}

		writeJSON(w, http.StatusOK, response{
			Success: true,
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, data response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
