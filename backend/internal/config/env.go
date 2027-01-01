package config

import "os"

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
}

func getEnvOrDefault(variable, defaultValue string) string {
	if env, ok := os.LookupEnv(variable); ok {
		return env
	}
	return defaultValue
}

func NewEnvService() *EnvService {
	fileServer := getEnvOrDefault("FILE_SERVER", "localhost:8080")

	return &EnvService{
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
	}
}
