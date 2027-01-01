package audio

import (
	"testing"

	"github.com/google/uuid"
)

const testAudioId = "7f9c24e8-3b12-4fef-91e0-5a2d8c1b6f3a"

func TestParseSttResponse(t *testing.T) {
	t.Run("transcript", func(t *testing.T) {
		response, err := ParseSttResponse([]byte(`{"audio_id":"` + testAudioId + `","status":"Ok","transcript":"olá, \"mundo\""}`))
		if err != nil {
			t.Fatal(err)
		}
		if response.AudioId != uuid.MustParse(testAudioId) || response.Status != SttStatusOk {
			t.Errorf("unexpected response: %+v", response)
		}
		if response.Transcript == nil || *response.Transcript != `olá, "mundo"` {
			t.Errorf("unexpected transcript: %v", response.Transcript)
		}
	})

	t.Run("empty transcript", func(t *testing.T) {
		response, err := ParseSttResponse([]byte(`{"audio_id":"` + testAudioId + `","status":"Ok","transcript":""}`))
		if err != nil {
			t.Fatal(err)
		}
		if response.Transcript == nil || *response.Transcript != "" {
			t.Errorf("unexpected transcript: %v", response.Transcript)
		}
	})

	t.Run("failure", func(t *testing.T) {
		response, err := ParseSttResponse([]byte(`{"audio_id":"` + testAudioId + `","status":"Failure","error":"no audio"}`))
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != SttStatusFailure || response.Error != "no audio" {
			t.Errorf("unexpected response: %+v", response)
		}
	})
}

func TestParseSttResponseInvalid(t *testing.T) {
	tests := map[string]string{
		"not JSON":              `Ok: hello`,
		"missing audio_id":      `{"status":"Ok","transcript":"hello"}`,
		"invalid audio_id":      `{"audio_id":"1","status":"Ok","transcript":"hello"}`,
		"missing status":        `{"audio_id":"` + testAudioId + `","transcript":"hello"}`,
		"unknown status":        `{"audio_id":"` + testAudioId + `","status":"ok","transcript":"hello"}`,
		"Ok without transcript": `{"audio_id":"` + testAudioId + `","status":"Ok"}`,
		"Failure without error": `{"audio_id":"` + testAudioId + `","status":"Failure"}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			if response, err := ParseSttResponse([]byte(body)); err == nil {
				t.Errorf("expected an error, got %+v", response)
			}
		})
	}
}
