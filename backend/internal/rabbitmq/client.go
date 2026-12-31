package rabbitmq

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/streadway/amqp"
)

type RabbitClientInterface interface {
	ConsumeMessages(route config.MessageRoute) (<-chan amqp.Delivery, error)
	PublishMessage(route config.MessageRoute, message []byte) error
	Close() error
	IsClosed() bool
}

type RabbitClient struct {
	conn    *amqp.Connection
	channel *amqp.Channel
	url     string
}

func newConnection(url string) (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to connect to RabbitMQ: %v", err)
	}

	channel, err := conn.Channel()
	if err != nil {
		conn.Close() // Ensure the connection is closed if channel creation fails
		return nil, nil, fmt.Errorf("failed to open channel: %v", err)
	}

	return conn, channel, nil
}

func NewRabbitClient(envService *config.EnvService) (*RabbitClient, error) {
	connectionURL := fmt.Sprintf("amqp://%s:%s@%s", envService.RabbitMQUser, envService.RabbitMQPassword, envService.RabbitMQServer)
	conn, channel, err := newConnection(connectionURL)
	if err != nil {
		return nil, err
	}

	return &RabbitClient{
		conn:    conn,
		channel: channel,
		url:     connectionURL,
	}, nil
}

// declareAndBind is used by both publishers and consumers, so their options
// can't drift apart: RabbitMQ rejects a redeclaration with different ones.
func (client *RabbitClient) declareAndBind(route config.MessageRoute) error {
	err := client.channel.ExchangeDeclare(
		route.Exchange, "direct", true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("failed to declare exchange: %v", err)
	}

	_, err = client.channel.QueueDeclare(
		route.Queue, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("failed to declare queue: %v", err)
	}

	err = client.channel.QueueBind(route.Queue, route.RoutingKey, route.Exchange, false, nil)
	if err != nil {
		return fmt.Errorf("failed to bind queue to exchange: %v", err)
	}
	return nil
}

func (client *RabbitClient) ConsumeMessages(route config.MessageRoute) (<-chan amqp.Delivery, error) {
	if err := client.declareAndBind(route); err != nil {
		return nil, err
	}

	msgs, err := client.channel.Consume(route.Queue, "", false, false, false, false, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to consume messages: %v", err)
	}

	return msgs, nil
}

func (client *RabbitClient) PublishMessage(route config.MessageRoute, message []byte) error {
	if err := client.declareAndBind(route); err != nil {
		return err
	}

	err := client.channel.Publish(
		route.Exchange, route.RoutingKey, false, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent, // survive a RabbitMQ restart
			Body:         message,
		})
	if err != nil {
		return fmt.Errorf("failed to publish message: %v", err)
	}
	return nil
}

func (client *RabbitClient) IsClosed() bool {
	return client.conn.IsClosed()
}

func (client *RabbitClient) Close() error {
	err := client.channel.Close()
	if err != nil {
		return fmt.Errorf("failed to close channel: %v", err)
	}
	err = client.conn.Close()
	if err != nil {
		return fmt.Errorf("failed to close connection: %v", err)
	}
	return nil
}

func (client *RabbitClient) Reconnect(ctx context.Context) error {
	var err error
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("context canceled while trying to reconnect")
		default:
			slog.Info("Attempting to reconnect to RabbitMQ...")
			client.conn, client.channel, err = newConnection(client.url)
			if err == nil {
				slog.Info("Reconnected to RabbitMQ successfully")
				return nil
			}
			slog.Error("Failed to reconnect to RabbitMQ", slog.String("error", err.Error()))
			time.Sleep(5 * time.Second) // Retry every 5 seconds
		}
	}
}
