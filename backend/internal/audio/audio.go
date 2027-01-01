package audio

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
)

type Audio struct {
	Id        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Extension string    `json:"extention"`
	MimeType  string    `json:"mime_type"`
	Size      *int64    `json:"size"` // in bytes, nil if it was saved before this was recorded

	Status     string  `json:"status"`     // pending, done or failed
	Transcript *string `json:"transcript"` // set if Status is done, but may be empty
	Error      *string `json:"error"`      // set if Status is failed

	CreatedAt time.Time `json:"created_at"`
}

type ListAudiosResponse struct {
	Audios  []Audio `json:"audios"`
	HasMore bool    `json:"has_more"`
}

type SaveAudioResponse struct {
	Id uuid.UUID `json:"id"`
}

func CreateAudioFolder() {
	_, err := os.Stat("audios")
	if errors.Is(err, os.ErrNotExist) {
		err = os.Mkdir("audios", os.ModePerm)
		if err != nil {
			fmt.Printf("ERROR: %v\n", err)
			os.Exit(1)
		}
	}
}
