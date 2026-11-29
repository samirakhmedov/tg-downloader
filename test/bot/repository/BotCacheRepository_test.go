package repository_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"tg-downloader/ent"
	"tg-downloader/ent/enttest"
	"tg-downloader/src/features/bot/data/repository"
	"tg-downloader/src/features/bot/domain/entity"

	_ "github.com/mattn/go-sqlite3"
)

var dsnCounter atomic.Int64

// uniqueDSN returns an in-memory SQLite DSN that is unique per call, so tests never share data.
func uniqueDSN(t *testing.T) string {
	t.Helper()

	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		default:
			return '_'
		}
	}, t.Name())

	return fmt.Sprintf("file:%s_%d?mode=memory&cache=shared&_fk=1", name, dsnCounter.Add(1))
}

// newTestClient opens an auto-migrated in-memory ent client that is closed when the test ends.
func newTestClient(t *testing.T) *ent.Client {
	t.Helper()

	client := enttest.Open(t, "sqlite3", uniqueDSN(t))
	t.Cleanup(func() { _ = client.Close() })

	return client
}

func TestBotCacheRepository_GetGroup_Found(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	if err := repo.WriteGroup(&entity.Group{GroupID: "-100", AdminUserName: "alice"}); err != nil {
		t.Fatalf("WriteGroup: %v", err)
	}

	got, err := repo.GetGroup("-100")
	if err != nil {
		t.Fatalf("GetGroup: %v", err)
	}
	if got.GroupID != "-100" || got.AdminUserName != "alice" {
		t.Fatalf("unexpected group: %+v", got)
	}
}

func TestBotCacheRepository_GetGroup_Absent(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	got, err := repo.GetGroup("missing")
	if err == nil {
		t.Fatalf("expected error, got group %+v", got)
	}
	if err.Error() != "no groups found" {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil group, got %+v", got)
	}
}

func TestBotCacheRepository_GetGroup_ClosedClient(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewBotCacheRepository(client)
	_ = client.Close()

	got, err := repo.GetGroup("-100")
	if err == nil {
		t.Fatalf("expected query error, got group %+v", got)
	}
	if got != nil {
		t.Fatalf("expected nil group, got %+v", got)
	}
}

func TestBotCacheRepository_WriteGroup_Success(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewBotCacheRepository(client)

	if err := repo.WriteGroup(&entity.Group{GroupID: "g1", AdminUserName: "bob"}); err != nil {
		t.Fatalf("WriteGroup: %v", err)
	}

	count, err := client.DbGroup.Query().Count(t.Context())
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 row, got %d", count)
	}
}

func TestBotCacheRepository_WriteGroup_DuplicateIdentificatorRejected(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	if err := repo.WriteGroup(&entity.Group{GroupID: "g1", AdminUserName: "bob"}); err != nil {
		t.Fatalf("first WriteGroup: %v", err)
	}
	if err := repo.WriteGroup(&entity.Group{GroupID: "g1", AdminUserName: "carol"}); err == nil {
		t.Fatal("expected duplicate identificator to be rejected")
	}
}

func TestBotCacheRepository_WriteGroup_EmptyAdminRejected(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	if err := repo.WriteGroup(&entity.Group{GroupID: "g1", AdminUserName: ""}); err == nil {
		t.Fatal("expected empty adminUserName to be rejected")
	}
	if _, err := repo.GetGroup("g1"); err == nil {
		t.Fatal("rejected group must not be stored")
	}
}

func TestBotCacheRepository_GetAllGroupsByUserName_FiltersByAdmin(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	for _, g := range []entity.Group{
		{GroupID: "g1", AdminUserName: "alice"},
		{GroupID: "g2", AdminUserName: "bob"},
		{GroupID: "g3", AdminUserName: "alice"},
	} {
		g := g
		if err := repo.WriteGroup(&g); err != nil {
			t.Fatalf("WriteGroup %s: %v", g.GroupID, err)
		}
	}

	groups, err := repo.GetAllGroupsByUserName("alice")
	if err != nil {
		t.Fatalf("GetAllGroupsByUserName: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	ids := map[string]bool{}
	for _, g := range groups {
		if g.AdminUserName != "alice" {
			t.Fatalf("unexpected admin %q", g.AdminUserName)
		}
		ids[g.GroupID] = true
	}
	if !ids["g1"] || !ids["g3"] {
		t.Fatalf("unexpected group ids: %v", ids)
	}
}

func TestBotCacheRepository_GetAllGroupsByUserName_None(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	groups, err := repo.GetAllGroupsByUserName("nobody")
	if err != nil {
		t.Fatalf("GetAllGroupsByUserName: %v", err)
	}
	if groups == nil || len(groups) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", groups)
	}
}

func TestBotCacheRepository_GetAllGroupsByUserName_ClosedClient(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewBotCacheRepository(client)
	_ = client.Close()

	groups, err := repo.GetAllGroupsByUserName("alice")
	if err == nil {
		t.Fatalf("expected query error, got %+v", groups)
	}
	if groups != nil {
		t.Fatalf("expected nil groups, got %+v", groups)
	}
}

func TestBotCacheRepository_DeleteGroup_RemovesRow(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	_ = repo.WriteGroup(&entity.Group{GroupID: "g1", AdminUserName: "alice"})
	_ = repo.WriteGroup(&entity.Group{GroupID: "g2", AdminUserName: "alice"})

	if err := repo.DeleteGroup("g1"); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if _, err := repo.GetGroup("g1"); err == nil {
		t.Fatal("deleted group must not be found")
	}
	if _, err := repo.GetGroup("g2"); err != nil {
		t.Fatalf("other group must remain: %v", err)
	}
}

func TestBotCacheRepository_DeleteGroup_MissingIsNoError(t *testing.T) {
	repo := repository.NewBotCacheRepository(newTestClient(t))

	if err := repo.DeleteGroup("missing"); err != nil {
		t.Fatalf("deleting a missing group must not fail: %v", err)
	}
}

func TestBotCacheRepository_DeleteGroup_ClosedClient(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewBotCacheRepository(client)
	_ = client.Close()

	if err := repo.DeleteGroup("g1"); err == nil {
		t.Fatal("expected error on closed client")
	}
}
