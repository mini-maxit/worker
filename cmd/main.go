package main

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"github.com/mini-maxit/worker/internal/config"
	"github.com/mini-maxit/worker/internal/docker"
	"github.com/mini-maxit/worker/internal/logger"
	"github.com/mini-maxit/worker/internal/rabbitmq"
	"github.com/mini-maxit/worker/internal/rabbitmq/consumer"
	"github.com/mini-maxit/worker/internal/rabbitmq/responder"
	"github.com/mini-maxit/worker/internal/scheduler"
	"github.com/mini-maxit/worker/internal/stages/executor"
	"github.com/mini-maxit/worker/internal/stages/packager"
	"github.com/mini-maxit/worker/internal/stages/verifier"
	"github.com/mini-maxit/worker/internal/storage"
	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/languages"
)

func main() {
	logger := logger.NewNamedLogger("main")

	logger.Info("Starting worker")

	// Load the configuration
	config := config.NewConfig()

	// Create docker client
	dCli, err := docker.NewDockerClient()
	if err != nil {
		logger.Fatalf("Failed to create Docker client: %s", err.Error())
	}

	images, err := languages.GetAllDockerImages()
	if err != nil {
		logger.Fatalf("Failed to list runtime images: %s", err.Error())
	}
	// Pull before consuming so the first submissions don't wait for a download, then pick up weekly rebuilds.
	dCli.RefreshImages(context.Background(), images)
	go docker.RefreshImagesPeriodically(context.Background(), dCli, images,
		constants.RuntimeImageRefreshHours*time.Hour)

	// Connect to RabbitMQ
	conn := rabbitmq.NewRabbitMqConnection(config)
	defer func() {
		if conn.IsClosed() {
			return
		}
		if err := conn.Close(); err != nil {
			logger.Error("Failed to close RabbitMQ connection", err)
		}
	}()

	// On SIGINT/SIGTERM close the connection: that ends Listen and lets main return normally,
	// which runs the deferred cleanup (and is when a -cover build writes its coverage data).
	// Unacked in-flight tasks are requeued by RabbitMQ.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		logger.Info("Shutdown signal received, closing RabbitMQ connection")
		if err := conn.Close(); err != nil {
			logger.Error("Failed to close RabbitMQ connection", err)
		}
	}()

	workerChannel := rabbitmq.NewRabbitMQChannel(conn)

	// Initialize the services
	storageService := storage.NewStorage(config.StorageBaseUrl)
	fileCache := storage.NewFileCache(config.CacheDirPath)
	if err := fileCache.InitCache(); err != nil {
		logger.Fatalf("Failed to initialize file cache: %v", err)
	}
	packager := packager.NewPackager(storageService, fileCache)
	executor := executor.NewExecutor(dCli)
	verifier := verifier.NewVerifier(config.VerifierFlags)
	responder := responder.NewResponder(workerChannel, config.PublishChanSize)
	defer func() {
		if err := responder.Close(); err != nil {
			logger.Error("Failed to close responder", err)
		}
	}()
	scheduler := scheduler.NewScheduler(config.MaxWorkers, packager, executor, verifier, responder)
	consumer := consumer.NewConsumer(
		workerChannel, config.ConsumeQueueName, config.MaxWorkers, scheduler, responder)

	// Start listening for messages; returns once the connection is closed.
	consumer.Listen()
	logger.Info("Worker stopped")
}
