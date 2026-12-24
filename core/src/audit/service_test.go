package audit

import (
	"context"
	"errors"
	"testing"
)

type testAuditService struct {
	event AuditEvent
}

func (s *testAuditService) Record(event AuditEvent) {
	s.event = event
}

func TestRecordWithContextUsesActorProvider(t *testing.T) {
	service := &testAuditService{}
	SetAuditService(service)
	SetActorProvider(func(context.Context) Actor {
		return Actor{ID: "user-1", Type: "user"}
	})
	t.Cleanup(func() {
		SetAuditService(nil)
		SetActorProvider(nil)
	})

	RecordWithContext(context.Background(), AuditEvent{Action: "query.execute"})

	if service.event.Actor.ID != "user-1" {
		t.Fatalf("expected actor id to be enriched, got %q", service.event.Actor.ID)
	}
	if service.event.Actor.Type != "user" {
		t.Fatalf("expected actor type to be enriched, got %q", service.event.Actor.Type)
	}
}

func TestRecordWithContextPreservesExplicitActor(t *testing.T) {
	service := &testAuditService{}
	SetAuditService(service)
	SetActorProvider(func(context.Context) Actor {
		return Actor{ID: "user-1", Type: "user"}
	})
	t.Cleanup(func() {
		SetAuditService(nil)
		SetActorProvider(nil)
	})

	RecordWithContext(context.Background(), AuditEvent{
		Action: "query.execute",
		Actor:  Actor{ID: "system", Type: "system"},
	})

	if service.event.Actor.ID != "system" {
		t.Fatalf("expected explicit actor id to be preserved, got %q", service.event.Actor.ID)
	}
	if service.event.Actor.Type != "system" {
		t.Fatalf("expected explicit actor type to be preserved, got %q", service.event.Actor.Type)
	}
}

func TestRecordWithContextSkipsPreparationWithoutService(t *testing.T) {
	enriched := false
	SetEventEnricher(func(_ context.Context, event AuditEvent) AuditEvent {
		enriched = true
		return event
	})
	t.Cleanup(func() {
		SetAuditService(nil)
		SetEventEnricher(nil)
	})

	SetAuditService(nil)
	RecordWithContext(context.Background(), AuditEvent{Action: "login.source"})
	Record(AuditEvent{Action: "login.source"})
	if enriched {
		t.Fatal("expected no enrichment when no audit service is registered")
	}

	service := &testAuditService{}
	SetAuditService(service)
	RecordWithContext(context.Background(), AuditEvent{Action: "login.source"})
	if !enriched {
		t.Fatal("expected enrichment when an audit service is registered")
	}
	if service.event.ID == "" {
		t.Fatal("expected the recorded event to be prepared")
	}
}

type fallibleService struct {
	testAuditService
	fail bool
}

func (s *fallibleService) RecordRequired(_ context.Context, event AuditEvent) error {
	if s.fail {
		return errors.New("private storage details")
	}
	s.event = event
	return nil
}

func TestRequiredAuditFailureBoundary(t *testing.T) {
	sink := &fallibleService{fail: true}
	SetAuditService(sink)
	t.Cleanup(func() { SetAuditService(nil) })
	ctx, cancel := WithFailureBoundary(t.Context())
	defer cancel()
	event := AuditEvent{Action: "query.execute"}
	if err := RecordRequired(t.Context(), event); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	RecordWithContext(ctx, event)
	if !errors.Is(context.Cause(ctx), ErrUnavailable) || t.Context().Err() != nil {
		t.Fatal("failed to isolate a nested write")
	}
	sink.fail = false
	if err := RecordRequired(t.Context(), event); err != nil || sink.event.ID == "" || sink.event.Action != event.Action {
		t.Fatal("lost preparation or service did not recover")
	}
	legacy := &testAuditService{}
	SetAuditService(legacy)
	if err := RecordRequired(t.Context(), event); err != nil || legacy.event.ID == "" {
		t.Fatal("legacy service skipped")
	}
	SetAuditService(nil)
	if err := RecordRequired(t.Context(), event); err != nil {
		t.Fatal(err)
	}
}
