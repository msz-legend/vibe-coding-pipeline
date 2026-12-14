package testutil

import (
	"context"
	"path/filepath"
	"testing"

	"taskservice/internal/notify"
	"taskservice/internal/service"
	"taskservice/internal/store"
)

type Fixture struct {
	Svc       *service.TaskService
	Publisher *notify.InMemoryPublisher
	Repo      *store.Repo
}

func NewFixture(t *testing.T) *Fixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	pub := &notify.InMemoryPublisher{}
	repo := store.NewRepo(db)
	_ = context.Background()
	return &Fixture{Svc: service.New(repo, pub), Publisher: pub, Repo: repo}
}
