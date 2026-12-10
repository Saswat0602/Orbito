package queue

import (
	"errors"

	"github.com/hibiken/asynq"
)

// ErrPermanent indicates a background job failed due to invalid input, deleted resources, or forbidden permissions and must not retry.
var ErrPermanent = errors.New("permanent job failure")

type permanentError struct {
	err error
}

func (e *permanentError) Error() string {
	if e.err == nil {
		return ErrPermanent.Error()
	}
	return e.err.Error()
}

func (e *permanentError) Unwrap() error {
	return e.err
}

func (e *permanentError) Is(target error) bool {
	return target == ErrPermanent || target == asynq.SkipRetry
}

// Permanent wraps err so neither asynq nor fallback workers retry an unrecoverable job.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	if IsPermanent(err) {
		return err
	}
	return &permanentError{err: err}
}

// IsPermanent reports whether err represents a non-retryable background job failure.
func IsPermanent(err error) bool {
	return errors.Is(err, ErrPermanent) || errors.Is(err, asynq.SkipRetry)
}

