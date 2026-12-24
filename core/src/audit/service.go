/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package audit

import (
	"context"
	"errors"
	"sync"
)

// AuditService defines the interface for recording system audit events.
type AuditService interface {
	Record(event AuditEvent)
}

// RequiredService can report a failed synchronous write without terminating
// the process. Record remains the contract for callers with no error path.
type RequiredService interface {
	AuditService
	RecordRequired(ctx context.Context, event AuditEvent) error
}

// ErrUnavailable deliberately withholds storage diagnostics from API callers.
var ErrUnavailable = errors.New("audit ledger unavailable")

type failureKey struct{}

// WithFailureBoundary cancels the operation when a nested RecordWithContext
// cannot persist an event. Only use this where the operation checks cancellation
// before dispatch and before publishing any final result. Call cancel on exit.
func WithFailureBoundary(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	return context.WithValue(ctx, failureKey{}, cancel), func() { cancel(context.Canceled) }
}

// ActorProvider enriches audit events with caller information from a request
// context when one is available.
type ActorProvider func(ctx context.Context) Actor

// EventEnricher enriches audit events with implementation-specific metadata
// derived from the current context or the event payload itself.
type EventEnricher func(ctx context.Context, event AuditEvent) AuditEvent

var (
	currentService       AuditService  = &noOpService{}
	currentActorProvider ActorProvider = noOpActorProvider
	currentEventEnricher EventEnricher = noOpEventEnricher
	mu                   sync.RWMutex
)

// Record captures an audit event using the globally configured audit service.
func Record(event AuditEvent) {
	mu.RLock()
	defer mu.RUnlock()
	if isNoOpService() {
		return
	}
	currentService.Record(prepareEvent(context.Background(), event, currentActorProvider, currentEventEnricher))
}

// RecordWithContext captures an audit event and enriches it from the supplied
// request context when an actor provider has been registered.
func RecordWithContext(ctx context.Context, event AuditEvent) {
	if cancel, ok := ctx.Value(failureKey{}).(context.CancelCauseFunc); ok {
		if err := RecordRequired(ctx, event); err != nil {
			cancel(err)
		}
		return
	}
	mu.RLock()
	defer mu.RUnlock()
	if isNoOpService() {
		return
	}
	currentService.Record(prepareEvent(ctx, event, currentActorProvider, currentEventEnricher))
}

// RecordRequired uses the configured service and the same event preparation as
// RecordWithContext. A disabled service remains disabled. Existing synchronous
// services retain their original contract until they implement RequiredService.
func RecordRequired(ctx context.Context, event AuditEvent) error {
	mu.RLock()
	defer mu.RUnlock()
	if isNoOpService() {
		return nil
	}
	event = prepareEvent(ctx, event, currentActorProvider, currentEventEnricher)
	if svc, ok := currentService.(RequiredService); ok {
		if err := svc.RecordRequired(ctx, event); err != nil {
			return ErrUnavailable
		}
	} else {
		currentService.Record(event)
	}
	return nil
}

// SetAuditService injects a concrete implementation of the AuditService.
// This is used by the EE binary to provide the real auditing engine.
func SetAuditService(svc AuditService) {
	mu.Lock()
	defer mu.Unlock()
	if svc == nil {
		svc = &noOpService{}
	}
	currentService = svc
}

// SetActorProvider injects an actor provider for request-scoped audit
// enrichment. Passing nil resets the provider to the default no-op behavior.
func SetActorProvider(provider ActorProvider) {
	mu.Lock()
	defer mu.Unlock()
	if provider == nil {
		provider = noOpActorProvider
	}
	currentActorProvider = provider
}

// SetEventEnricher injects an event enricher for request- and system-scoped
// audit metadata. Passing nil resets the enricher to the default no-op
// behavior.
func SetEventEnricher(enricher EventEnricher) {
	mu.Lock()
	defer mu.Unlock()
	if enricher == nil {
		enricher = noOpEventEnricher
	}
	currentEventEnricher = enricher
}

// noOpService is the default implementation that drops all events.
type noOpService struct{}

func (s *noOpService) Record(event AuditEvent) {}

// isNoOpService reports whether no audit service is registered, so callers can
// skip event preparation. Callers must hold mu.
func isNoOpService() bool {
	_, ok := currentService.(*noOpService)
	return ok
}

func noOpActorProvider(context.Context) Actor {
	return Actor{}
}

func noOpEventEnricher(_ context.Context, event AuditEvent) AuditEvent {
	return event
}
