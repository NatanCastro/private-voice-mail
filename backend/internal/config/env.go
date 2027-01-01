package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// MessageRoute is where a RabbitMQ message goes: published to Exchange with
// RoutingKey, and delivered to Queue.
type MessageRoute struct {
	Exchange   string
	RoutingKey string
	Queue      string
}

type EnvService struct {
	ListenAddress string

	// FileServer is the address in the stored file URLs, FileServerInternal is
	// where the API uploads to. They differ when the API runs in a container.
	FileServer         string
	FileServerInternal string
	FileServerUser     string
	FileServerPassword string

	// rabbitmq variables
	RabbitMQServer   string
	RabbitMQUser     string
	RabbitMQPassword string
	SttRequestRoute  MessageRoute
	SttResponseRoute MessageRoute

	DatabaseUrl string

	CorsAllowedOrigin string

	// CookieSecure makes browsers send the session cookie only over HTTPS
	CookieSecure bool

	// TrustProxy takes the IP of the client from the X-Forwarded-For of a
	// reverse proxy. Only for when nobody can reach the API without the proxy.
	TrustProxy bool

	// Limits. The number of attempts is explained in the auth package.
	MaxAudioBytes           int64
	AccountStorageBytes     int64
	MaxJsonBytes            int64
	LoginAttemptsPerAccount int
	LoginAttemptsPerIp      int
	SignUpsPerIp            int
}

const megabyte = 1 << 20

func getEnvOrDefault(variable, defaultValue string) string {
	if env, ok := os.LookupEnv(variable); ok {
		return env
	}
	return defaultValue
}

// settings reads positive numbers and booleans, and keeps the errors of all of them.
type settings struct {
	errs []error
}

func (s *settings) get(variable string, defaultValue int64) int64 {
	text := os.Getenv(variable)
	if text == "" {
		return defaultValue
	}
	// 31 bits, so that the megabytes still fit when converted to bytes
	value, err := strconv.ParseInt(text, 10, 32)
	if err != nil || value < 1 {
		s.errs = append(s.errs, fmt.Errorf("invalid %s %q: expected a positive whole number", variable, text))
		return defaultValue
	}
	return value
}

func (s *settings) getBool(variable string) bool {
	text := os.Getenv(variable)
	if text == "" {
		return false
	}
	value, err := strconv.ParseBool(text)
	if err != nil {
		s.errs = append(s.errs, fmt.Errorf("invalid %s %q: expected true or false", variable, text))
	}
	return value
}

// NewEnvService fails if a variable has an invalid value, instead of running
// with a limit or a protection other than the intended one.
func NewEnvService() (*EnvService, error) {
	var settings settings

	fileServer := getEnvOrDefault("FILE_SERVER", "localhost:8080")

	env := &EnvService{
		ListenAddress: getEnvOrDefault("LISTEN_ADDRESS", "localhost:8000"),

		FileServer:         fileServer,
		FileServerInternal: getEnvOrDefault("FILE_SERVER_INTERNAL", fileServer),
		FileServerUser:     getEnvOrDefault("FILE_SERVER_USER", "upload_user"),
		FileServerPassword: getEnvOrDefault("FILE_SERVER_PASSWORD", "pass"),

		RabbitMQServer:   getEnvOrDefault("RABBITMQ_SERVER", "localhost:5672"),
		RabbitMQUser:     getEnvOrDefault("RABBITMQ_USER", "user"),
		RabbitMQPassword: getEnvOrDefault("RABBITMQ_PASSWORD", "password"),
		SttRequestRoute: MessageRoute{
			Exchange:   getEnvOrDefault("STT_REQUEST_EXCHANGE", "stt_request_exchange"),
			RoutingKey: getEnvOrDefault("STT_REQUEST_ROUTINGKEY", "request"),
			Queue:      getEnvOrDefault("STT_REQUEST_QUEUE", "stt_request"),
		},
		SttResponseRoute: MessageRoute{
			Exchange:   getEnvOrDefault("STT_RESPONSE_EXCHANGE", "stt_reponse_exchange"),
			RoutingKey: getEnvOrDefault("STT_RESPONSE_ROUTINGKEY", "response"),
			Queue:      getEnvOrDefault("STT_RESPONSE_QUEUE", "stt_response"),
		},

		DatabaseUrl: getEnvOrDefault("DATABASE_URL", "postgres://user:pass@localhost:5432/audio_mail"),

		CorsAllowedOrigin: getEnvOrDefault("CORS_ALLOWED_ORIGIN", "http://localhost:5173"),

		CookieSecure: settings.getBool("COOKIE_SECURE"),
		TrustProxy:   settings.getBool("TRUST_PROXY"),

		MaxAudioBytes:           settings.get("MAX_AUDIO_MB", 25) * megabyte,
		AccountStorageBytes:     settings.get("ACCOUNT_STORAGE_MB", 500) * megabyte,
		MaxJsonBytes:            settings.get("MAX_JSON_BYTES", 4096),
		LoginAttemptsPerAccount: int(settings.get("LOGIN_ATTEMPTS_PER_ACCOUNT", 10)),
		LoginAttemptsPerIp:      int(settings.get("LOGIN_ATTEMPTS_PER_IP", 60)),
		SignUpsPerIp:            int(settings.get("SIGNUPS_PER_IP", 20)),
	}
	return env, errors.Join(settings.errs...)
}
