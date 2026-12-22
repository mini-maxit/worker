package rabbitmq

import (
	"time"

	"github.com/mini-maxit/worker/internal/config"
	"github.com/mini-maxit/worker/internal/logger"
	ch "github.com/mini-maxit/worker/internal/rabbitmq/channel"
	"github.com/mini-maxit/worker/pkg/constants"
	amqp "github.com/rabbitmq/amqp091-go"
)

func NewRabbitMqConnection(config *config.Config) *amqp.Connection {
	logger := logger.NewNamedLogger("rabbitmq")

	logger.Info("Establishing connection to RabbitMQ")
	rabbitMQURL := config.RabbitMQURL

	var err error
	for v := range constants.RabbitMQReconnectTries {
		var conn *amqp.Connection
		conn, err = amqp.Dial(rabbitMQURL)
		if err != nil {
			logger.Warnf("Failed to connect to RabbitMQ: %s", err.Error())
			time.Sleep(2 * time.Second * time.Duration(v))
			continue
		}
		logger.Info("Connection to RabbitMQ established")
		return conn
	}

	logger.Panicf("Failed to connect to RabbitMQ: %s", err)
	return nil
}

func NewRabbitMQChannel(conn *amqp.Connection) ch.Channel {
	logger := logger.NewNamedLogger("rabbitmq")

	logger.Info("Creating RabbitMQ channel")

	amqpCh, err := conn.Channel()
	if err != nil {
		logger.Panicf("Failed to open a channel: %s", err)
	}

	return ch.NewAmqpChannel(amqpCh)
}
