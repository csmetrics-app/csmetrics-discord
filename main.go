package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"csmetrics-discord/database"
	"csmetrics-discord/linkapi"
	"csmetrics-discord/recap"
	"csmetrics-discord/rolesync"

	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}

	log.Println("Starting CSMetrics Discord Bot...")

	// Initialize database
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	if err := database.InitDB(ctx); err != nil {
		cancel()
		log.Fatalf("Failed to initialize database: %v", err)
	}

	cancel()

	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)

	if err := database.InitWebsiteDB(ctx); err != nil {
		cancel()
		log.Fatalf("Failed to initialize website database: %v", err)
	}

	cancel()

	log.Println("Connected to CSMetrics website database")
	defer database.CloseDB()

	log.Println("Connected to PostgreSQL")

	if os.Getenv("DISCORD_LINK_API_TOKEN") == "" {
		log.Fatal("DISCORD_LINK_API_TOKEN is not set")
	}

	// Initialize Discord
	discordClient := initDiscord()
	if discordClient == nil {
		log.Fatal("Failed to initialize Discord client")
	}

	defer discordClient.Close(context.Background())

	go recap.StartWorker(discordClient)
	go rolesync.StartWorker(discordClient)

	// Initialize private link API
	linkAPIAddr := os.Getenv("DISCORD_LINK_API_ADDR")
	if linkAPIAddr == "" {
		linkAPIAddr = "127.0.0.1:8090"
	}

	linkServer := linkapi.NewServer(linkAPIAddr, notifyDiscordLink)

	go func() {
		log.Printf("Link API listening on %s", linkAPIAddr)

		if err := linkServer.ListenAndServe(); err != nil &&
			err != http.ErrServerClosed {
			log.Printf("Link API server error: %v", err)
		}
	}()

	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := linkServer.Shutdown(ctx); err != nil {
			log.Printf("Link API shutdown error: %v", err)
		}
	}()

	// Wait for shutdown signal
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)

	<-stop

	log.Println("Shutting down...")
}
