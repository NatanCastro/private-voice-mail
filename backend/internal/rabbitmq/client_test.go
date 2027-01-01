package rabbitmq

import (
	"bytes"
	"fmt"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/google/uuid"
	"github.com/streadway/amqp"
)

// These tests need a real RabbitMQ, given as host:port in TEST_RABBITMQ_SERVER.
// The credentials come from RABBITMQ_USER and RABBITMQ_PASSWORD, as in the API.

// The client waits reconnectDelay before connecting again.
const receiveTimeout = reconnectDelay + 10*time.Second

// proxy sits between the client and RabbitMQ, to break their connection as a
// network failure would: without the client asking for it.
type proxy struct {
	listener net.Listener
	target   string

	mu    sync.Mutex
	conns []net.Conn
	// The connection is cut instead of forwarding data that contains cutOn
	cutOn []byte
}

func startProxy(t *testing.T, target string) *proxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{listener: listener, target: target}
	t.Cleanup(func() {
		listener.Close()
		p.cut()
	})
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				client.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, client, server)
			p.mu.Unlock()
			go p.forward(server, client)
			go p.forward(client, server)
		}
	}()
	return p
}

func (p *proxy) forward(dst, src net.Conn) {
	defer dst.Close()
	defer src.Close()
	buf := make([]byte, 64*1024)
	for {
		n, err := src.Read(buf)
		if err != nil {
			return
		}
		p.mu.Lock()
		cut := p.cutOn != nil && bytes.Contains(buf[:n], p.cutOn)
		p.mu.Unlock()
		if cut {
			return
		}
		if _, err := dst.Write(buf[:n]); err != nil {
			return
		}
	}
}

func (p *proxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range p.conns {
		conn.Close()
	}
	p.conns = nil
}

func (p *proxy) cutWhenSending(data string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cutOn = []byte(data)
}

type fixture struct {
	client *RabbitClient
	proxy  *proxy
	route  config.MessageRoute
	direct *amqp.Channel // connected to RabbitMQ without the proxy
}

func setup(t *testing.T) *fixture {
	t.Helper()
	server := os.Getenv("TEST_RABBITMQ_SERVER")
	if server == "" {
		t.Skip("TEST_RABBITMQ_SERVER is not set")
	}

	env, err := config.NewEnvService()
	if err != nil {
		t.Fatal(err)
	}
	directURL := fmt.Sprintf("amqp://%s@%s", url.UserPassword(env.RabbitMQUser, env.RabbitMQPassword), server)
	conn, err := amqp.Dial(directURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	direct, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}

	id := uuid.NewString()
	route := config.MessageRoute{Exchange: "test_exchange_" + id, RoutingKey: "test", Queue: "test_queue_" + id}
	t.Cleanup(func() {
		direct.QueueDelete(route.Queue, false, false, false)
		direct.ExchangeDelete(route.Exchange, false, false)
	})

	p := startProxy(t, server)
	env.RabbitMQServer = p.listener.Addr().String()
	client, err := NewRabbitClient(env)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })

	return &fixture{client: client, proxy: p, route: route, direct: direct}
}

// receive waits for a message and acknowledges it. It skips other messages that
// are being delivered again: a connection can be lost before their ack arrives.
func receive(t *testing.T, deliveries <-chan amqp.Delivery, want string) {
	t.Helper()
	timeout := time.After(receiveTimeout)
	for {
		select {
		case delivery, ok := <-deliveries:
			if !ok {
				t.Fatalf("deliveries closed while waiting for %q", want)
			}
			if err := delivery.Ack(false); err != nil {
				t.Fatal(err)
			}
			if string(delivery.Body) == want {
				return
			}
			if !delivery.Redelivered {
				t.Fatalf("expected %q, got %q", want, delivery.Body)
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %q", want)
		}
	}
}

func TestPublishedMessageIsInTheQueue(t *testing.T) {
	f := setup(t)
	if err := f.client.PublishMessage(f.route, []byte("hello")); err != nil {
		t.Fatal(err)
	}

	// It was confirmed, so there is nothing to wait for
	message, ok, err := f.direct.Get(f.route.Queue, true)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("the queue is empty")
	}
	if string(message.Body) != "hello" {
		t.Errorf("unexpected body: %q", message.Body)
	}
	if message.DeliveryMode != amqp.Persistent {
		t.Errorf("the message is not persistent")
	}
}

func TestPublishFailsWithoutConfirmation(t *testing.T) {
	f := setup(t)
	f.proxy.cutWhenSending("lost message")

	if err := f.client.PublishMessage(f.route, []byte("lost message")); err == nil {
		t.Error("expected an error for a message RabbitMQ never received")
	}
}

func TestReconnect(t *testing.T) {
	f := setup(t)
	deliveries, err := f.client.ConsumeMessages(f.route)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.client.PublishMessage(f.route, []byte("before")); err != nil {
		t.Fatal(err)
	}
	receive(t, deliveries, "before")

	f.proxy.cut()

	// Published by someone else while the client is disconnected
	err = f.direct.Publish(f.route.Exchange, f.route.RoutingKey, false, false, amqp.Publishing{Body: []byte("during")})
	if err != nil {
		t.Fatal(err)
	}
	receive(t, deliveries, "during")

	if err := f.client.PublishMessage(f.route, []byte("after")); err != nil {
		t.Fatalf("could not publish after reconnecting: %v", err)
	}
	receive(t, deliveries, "after")

	if err := f.client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case delivery, ok := <-deliveries:
		if ok {
			t.Errorf("unexpected message after Close: %q", delivery.Body)
		}
	case <-time.After(receiveTimeout):
		t.Error("Close did not end the deliveries")
	}
}
