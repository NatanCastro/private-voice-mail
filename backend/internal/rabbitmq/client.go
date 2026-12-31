package rabbitmq

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/streadway/amqp"
)

const (
	reconnectDelay = 5 * time.Second
	publishTimeout = 5 * time.Second
)

type RabbitClientInterface interface {
	ConsumeMessages(route config.MessageRoute) (<-chan amqp.Delivery, error)
	PublishMessage(route config.MessageRoute, message []byte) error
	Close() error
	IsClosed() bool
}

type RabbitClient struct {
	url string

	// ctx is canceled by Close, to stop reconnecting
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.RWMutex // guards conn and channel, which Reconnect replaces
	conn    *amqp.Connection
	channel *amqp.Channel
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
	connectionURL := fmt.Sprintf("amqp://%s@%s", url.UserPassword(envService.RabbitMQUser, envService.RabbitMQPassword), envService.RabbitMQServer)
	conn, channel, err := newConnection(connectionURL)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	return &RabbitClient{
		url:     connectionURL,
		ctx:     ctx,
		cancel:  cancel,
		conn:    conn,
		channel: channel,
	}, nil
}

func (client *RabbitClient) currentChannel() *amqp.Channel {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.channel
}

func (client *RabbitClient) currentConnection() *amqp.Connection {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.conn
}

// declareAndBind is used by both publishers and consumers, so their options
// can't drift apart: RabbitMQ rejects a redeclaration with different ones.
func declareAndBind(channel *amqp.Channel, route config.MessageRoute) error {
	err := channel.ExchangeDeclare(
		route.Exchange, "direct", true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("failed to declare exchange: %v", err)
	}

	_, err = channel.QueueDeclare(
		route.Queue, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("failed to declare queue: %v", err)
	}

	err = channel.QueueBind(route.Queue, route.RoutingKey, route.Exchange, false, nil)
	if err != nil {
		return fmt.Errorf("failed to bind queue to exchange: %v", err)
	}
	return nil
}

// ConsumeMessages returns a channel that keeps delivering messages after the
// connection to RabbitMQ is lost and restored. It is closed by Close.
func (client *RabbitClient) ConsumeMessages(route config.MessageRoute) (<-chan amqp.Delivery, error) {
	msgs, err := client.consume(route)
	if err != nil {
		return nil, err
	}

	deliveries := make(chan amqp.Delivery)
	go func() {
		defer close(deliveries)
		for {
			for msg := range msgs {
				select {
				case deliveries <- msg:
				case <-client.ctx.Done():
					return
				}
			}

			// msgs is closed when the connection or its channel is closed
			for {
				if client.ctx.Err() != nil {
					return
				}
				if err := client.Reconnect(client.ctx); err != nil {
					return
				}
				msgs, err = client.consume(route)
				if err == nil {
					break
				}
				slog.Error("Failed to consume messages after reconnecting", slog.String("error", err.Error()))
			}
		}
	}()

	return deliveries, nil
}

func (client *RabbitClient) consume(route config.MessageRoute) (<-chan amqp.Delivery, error) {
	channel := client.currentChannel()
	if err := declareAndBind(channel, route); err != nil {
		return nil, err
	}

	msgs, err := channel.Consume(route.Queue, "", false, false, false, false, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to consume messages: %v", err)
	}

	return msgs, nil
}

// PublishMessage returns nil only after RabbitMQ confirms that it has the
// message. After a timeout the message may still have been delivered.
func (client *RabbitClient) PublishMessage(route config.MessageRoute, message []byte) error {
	ctx, cancel := context.WithTimeout(client.ctx, publishTimeout)
	defer cancel()

	// The amqp calls take no context and can block while the connection is
	// stalled, so they run apart. They return once it recovers or is closed.
	result := make(chan error, 1)
	go func() { result <- client.publish(ctx, route, message) }()

	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return fmt.Errorf("failed to publish message: no confirmation from RabbitMQ: %w", ctx.Err())
	}
}

// publish opens a channel for this message alone: amqp channels can't be shared
// by concurrent calls that wait for replies, and with a single message there is
// only one confirmation to expect.
func (client *RabbitClient) publish(ctx context.Context, route config.MessageRoute, message []byte) error {
	channel, err := client.currentConnection().Channel()
	if err != nil {
		return fmt.Errorf("failed to open publishing channel: %w", err)
	}
	defer channel.Close()

	if err := channel.Confirm(false); err != nil {
		return fmt.Errorf("failed to enable publisher confirms: %w", err)
	}
	// Buffered, so the connection never blocks on a confirmation nobody reads
	confirmations := channel.NotifyPublish(make(chan amqp.Confirmation, 1))

	if err := declareAndBind(channel, route); err != nil {
		return err
	}

	// Don't send a message already reported as failed
	if err := ctx.Err(); err != nil {
		return err
	}

	err = channel.Publish(
		route.Exchange, route.RoutingKey, false, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent, // survive a RabbitMQ restart
			Body:         message,
		})
	if err != nil {
		return fmt.Errorf("failed to publish message: %w", err)
	}

	// Closed without a confirmation if the channel or connection is lost
	confirmation, ok := <-confirmations
	if !ok {
		return fmt.Errorf("failed to publish message: channel closed before the confirmation")
	}
	if !confirmation.Ack {
		return fmt.Errorf("failed to publish message: rejected by RabbitMQ")
	}
	return nil
}

func (client *RabbitClient) IsClosed() bool {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.conn.IsClosed()
}

func (client *RabbitClient) Close() error {
	client.cancel()

	client.mu.Lock()
	defer client.mu.Unlock()
	// Closing the connection also closes its channel
	if err := client.conn.Close(); err != nil {
		return fmt.Errorf("failed to close connection: %v", err)
	}
	return nil
}

// Reconnect replaces the connection, retrying until it succeeds or ctx is
// canceled.
func (client *RabbitClient) Reconnect(ctx context.Context) error {
	for {
		slog.Info("Reconnecting to RabbitMQ", slog.Duration("in", reconnectDelay))
		select {
		case <-ctx.Done():
			return fmt.Errorf("context canceled while trying to reconnect")
		case <-time.After(reconnectDelay):
		}

		conn, channel, err := newConnection(client.url)
		if err != nil {
			slog.Error("Failed to reconnect to RabbitMQ", slog.String("error", err.Error()))
			continue
		}

		client.mu.Lock()
		if ctx.Err() != nil {
			client.mu.Unlock()
			conn.Close()
			return fmt.Errorf("context canceled while trying to reconnect")
		}
		client.conn.Close() // still open if only its channel was closed
		client.conn, client.channel = conn, channel
		client.mu.Unlock()

		slog.Info("Reconnected to RabbitMQ successfully")
		return nil
	}
}
