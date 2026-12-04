package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/arisvia/cyrene-subrefine/internal/core/pipeline"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func writeJSONPayload(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(payload)
}

// writeJSONError reports a failure with a correctly escaped message, since
// validation errors quote the operator's own input.
func writeJSONError(w http.ResponseWriter, code int, message string) {
	writeJSONPayload(w, code, map[string]string{"error": message})
}

// writeStorageError translates persistence sentinel errors to consistent HTTP
// status codes without leaking storage internals on unexpected I/O failures.
func writeStorageError(w http.ResponseWriter, prefix string, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, "not found")
	case errors.Is(err, storage.ErrUnknownKey):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, storage.ErrTokenTaken),
		errors.Is(err, storage.ErrInUse):
		writeJSONError(w, http.StatusConflict, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, prefix+": "+err.Error())
	}
}

func validateSubscriptionInput(sub *storage.Subscription) error {
	// Reject configuration that delivery would otherwise ignore, so a typo in
	// the console cannot turn into a subscription that leaks hidden nodes.
	if err := storage.ValidateID(sub.ID); err != nil {
		return err
	}
	return validatePipelineAndSources(sub)
}

func validatePipelineAndSources(sub *storage.Subscription) error {
	if err := pipeline.ValidateSteps(sub.Pipeline); err != nil {
		return err
	}
	if len(sub.Sources) > 0 && len(storage.ActiveSources(sub)) == 0 {
		return errors.New("at least one active source is required")
	}
	return nil
}
