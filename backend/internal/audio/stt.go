package audio

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

const (
	SttStatusOk      = "Ok"
	SttStatusFailure = "Failure"
)

// SttRequest is the message that asks stt-backend for a transcription.
type SttRequest struct {
	AudioId  uuid.UUID `json:"audio_id"`
	AudioUrl string    `json:"audio_url"`
	Language string    `json:"language"`
}

// SttResponse is the message stt-backend answers with.
type SttResponse struct {
	AudioId    uuid.UUID `json:"audio_id"`
	Status     string    `json:"status"`
	Transcript *string   `json:"transcript"` // never nil if Status is SttStatusOk, but may be empty
	Error      string    `json:"error"`      // set if Status is SttStatusFailure
}

func ParseSttResponse(data []byte) (*SttResponse, error) {
	var response SttResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("invalid stt response: %w", err)
	}
	if response.AudioId == uuid.Nil {
		return nil, errors.New("invalid stt response: missing audio_id")
	}

	switch response.Status {
	case SttStatusOk:
		if response.Transcript == nil {
			return nil, errors.New("invalid stt response: missing transcript")
		}
	case SttStatusFailure:
		if response.Error == "" {
			return nil, errors.New("invalid stt response: missing error")
		}
	default:
		return nil, fmt.Errorf("invalid stt response: unknown status %q", response.Status)
	}
	return &response, nil
}
