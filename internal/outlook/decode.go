package outlook

import (
	"bytes"
	"encoding/json"
	"fmt"

	"drilling-dispatcher/internal/models"
)

type candidateWire struct {
	EntryID     string          `json:"EntryID"`
	Subject     string          `json:"Subject"`
	Received    string          `json:"Received"`
	Attachments json.RawMessage `json:"Attachments"`
}

// decodeCandidates accepts both a JSON array and a single object (PS 5.1 quirk).
func decodeCandidates(raw []byte) ([]models.OutlookCandidate, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var wires []candidateWire
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &wires); err != nil {
			return nil, fmt.Errorf("outlook: разбор списка писем: %w", err)
		}
	} else {
		var single candidateWire
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, fmt.Errorf("outlook: разбор письма: %w", err)
		}
		wires = append(wires, single)
	}

	out := make([]models.OutlookCandidate, 0, len(wires))
	for _, wire := range wires {
		out = append(out, models.OutlookCandidate{
			EntryID:     wire.EntryID,
			Subject:     wire.Subject,
			Received:    wire.Received,
			Attachments: decodeStringList(wire.Attachments),
		})
	}
	return out, nil
}

func decodeStringList(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil && single != "" {
		return []string{single}
	}
	return nil
}

type savedWire struct {
	ID    string `json:"Id"`
	File  string `json:"File"`
	Error string `json:"Error"`
}

// decodeSaved accepts both a JSON array and a single object.
func decodeSaved(raw []byte) ([]savedWire, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []savedWire
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("outlook: разбор результата экспорта: %w", err)
		}
		return list, nil
	}
	var single savedWire
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return nil, fmt.Errorf("outlook: разбор результата экспорта: %w", err)
	}
	return []savedWire{single}, nil
}
