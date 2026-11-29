package repository_test

import (
	"reflect"
	"testing"

	"tg-downloader/src/features/bot/data/repository"
	"tg-downloader/src/features/bot/domain/entity"
)

func TestTaskRepository_CreateTask_New(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	got, err := repo.CreateTask("https://example.com/v1", 11, 101)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if got.ID == 0 {
		t.Fatal("expected a generated id")
	}
	if got.Link != "https://example.com/v1" {
		t.Fatalf("unexpected link %q", got.Link)
	}
	if got.Status != entity.TaskStatusPending {
		t.Fatalf("expected status %q, got %q", entity.TaskStatusPending, got.Status)
	}
	if !reflect.DeepEqual(got.GroupIDs, []int64{11}) {
		t.Fatalf("unexpected GroupIDs %v", got.GroupIDs)
	}
	if !reflect.DeepEqual(got.StatusMessageIDs, map[int64]int{11: 101}) {
		t.Fatalf("unexpected StatusMessageIDs %v", got.StatusMessageIDs)
	}
}

func TestTaskRepository_CreateTask_SameLinkMergesGroup(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	first, err := repo.CreateTask("https://example.com/v1", 11, 101)
	if err != nil {
		t.Fatalf("first CreateTask: %v", err)
	}
	second, err := repo.CreateTask("https://example.com/v1", 22, 202)
	if err != nil {
		t.Fatalf("second CreateTask: %v", err)
	}

	if second.ID != first.ID {
		t.Fatalf("expected the same task, got ids %d and %d", first.ID, second.ID)
	}
	if !reflect.DeepEqual(second.GroupIDs, []int64{11, 22}) {
		t.Fatalf("unexpected GroupIDs %v", second.GroupIDs)
	}
	if !reflect.DeepEqual(second.StatusMessageIDs, map[int64]int{11: 101, 22: 202}) {
		t.Fatalf("unexpected StatusMessageIDs %v", second.StatusMessageIDs)
	}
}

func TestTaskRepository_CreateTask_EmptyLinkRejected(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	got, err := repo.CreateTask("", 11, 101)
	if err == nil {
		t.Fatalf("expected empty link to be rejected, got %+v", got)
	}
	if got != nil {
		t.Fatalf("expected nil task, got %+v", got)
	}
}

func TestTaskRepository_CreateTask_ClosedClient(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewTaskRepository(client)
	_ = client.Close()

	if got, err := repo.CreateTask("https://example.com/v1", 11, 101); err == nil {
		t.Fatalf("expected error, got %+v", got)
	}
}

func TestTaskRepository_GetNextTask_LowestPendingID(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	first, _ := repo.CreateTask("https://example.com/a", 1, 1)
	second, _ := repo.CreateTask("https://example.com/b", 1, 2)
	_, _ = repo.CreateTask("https://example.com/c", 1, 3)

	got, err := repo.GetNextTask()
	if err != nil {
		t.Fatalf("GetNextTask: %v", err)
	}
	if got.ID != first.ID {
		t.Fatalf("expected lowest id %d, got %d", first.ID, got.ID)
	}

	if err := repo.MarkTaskInProgress(first.ID); err != nil {
		t.Fatalf("MarkTaskInProgress: %v", err)
	}

	got, err = repo.GetNextTask()
	if err != nil {
		t.Fatalf("GetNextTask after mark: %v", err)
	}
	if got.ID != second.ID {
		t.Fatalf("expected in_progress task to be skipped, got id %d want %d", got.ID, second.ID)
	}
}

func TestTaskRepository_GetNextTask_EmptyQueue(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	got, err := repo.GetNextTask()
	if err == nil {
		t.Fatalf("expected error on empty queue, got %+v", got)
	}
	if got != nil {
		t.Fatalf("expected nil task, got %+v", got)
	}
}

func TestTaskRepository_GetNextTask_OnlyInProgress(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 1, 1)
	if err := repo.MarkTaskInProgress(created.ID); err != nil {
		t.Fatalf("MarkTaskInProgress: %v", err)
	}

	if got, err := repo.GetNextTask(); err == nil {
		t.Fatalf("expected error when nothing is pending, got %+v", got)
	}
}

func TestTaskRepository_MarkTaskInProgress_SetsStatus(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 1, 1)
	if err := repo.MarkTaskInProgress(created.ID); err != nil {
		t.Fatalf("MarkTaskInProgress: %v", err)
	}

	got, err := repo.FindTaskByLink("https://example.com/a")
	if err != nil {
		t.Fatalf("FindTaskByLink: %v", err)
	}
	if got.Status != entity.TaskStatusInProgress {
		t.Fatalf("expected status %q, got %q", entity.TaskStatusInProgress, got.Status)
	}
}

func TestTaskRepository_MarkTaskInProgress_UnknownID(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	if err := repo.MarkTaskInProgress(9999); err == nil {
		t.Fatal("expected error for unknown task id")
	}
}

func TestTaskRepository_DeleteTask(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 1, 1)
	if err := repo.DeleteTask(created.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	if got, err := repo.FindTaskByLink("https://example.com/a"); err == nil {
		t.Fatalf("deleted task must not be found, got %+v", got)
	}
	if err := repo.DeleteTask(created.ID); err != nil {
		t.Fatalf("deleting a missing task must not fail: %v", err)
	}
}

func TestTaskRepository_FindTaskByLink(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 1, 1)

	got, err := repo.FindTaskByLink("https://example.com/a")
	if err != nil {
		t.Fatalf("FindTaskByLink: %v", err)
	}
	if got.ID != created.ID {
		t.Fatalf("expected id %d, got %d", created.ID, got.ID)
	}

	absent, err := repo.FindTaskByLink("https://example.com/missing")
	if err == nil {
		t.Fatalf("expected error for absent link, got %+v", absent)
	}
	if absent != nil {
		t.Fatalf("expected nil task, got %+v", absent)
	}
}

func TestAddGroupToTask_ExistingGroupIsNoOp(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 11, 101)

	// Same group with a different message id: must change nothing.
	if err := repo.AddGroupToTask(created.ID, 11, 999); err != nil {
		t.Fatalf("AddGroupToTask: %v", err)
	}

	got, err := repo.FindTaskByLink("https://example.com/a")
	if err != nil {
		t.Fatalf("FindTaskByLink: %v", err)
	}
	if !reflect.DeepEqual(got.GroupIDs, []int64{11}) {
		t.Fatalf("GroupIDs changed: %v", got.GroupIDs)
	}
	if !reflect.DeepEqual(got.StatusMessageIDs, map[int64]int{11: 101}) {
		t.Fatalf("StatusMessageIDs changed: %v", got.StatusMessageIDs)
	}
}

func TestAddGroupToTask_NewGroupAppended(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	created, _ := repo.CreateTask("https://example.com/a", 11, 101)

	if err := repo.AddGroupToTask(created.ID, 22, 202); err != nil {
		t.Fatalf("AddGroupToTask: %v", err)
	}

	got, err := repo.FindTaskByLink("https://example.com/a")
	if err != nil {
		t.Fatalf("FindTaskByLink: %v", err)
	}
	if !reflect.DeepEqual(got.GroupIDs, []int64{11, 22}) {
		t.Fatalf("unexpected GroupIDs %v", got.GroupIDs)
	}
	if !reflect.DeepEqual(got.StatusMessageIDs, map[int64]int{11: 101, 22: 202}) {
		t.Fatalf("unexpected StatusMessageIDs %v", got.StatusMessageIDs)
	}
}

func TestAddGroupToTask_NilStatusMessageIDs(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewTaskRepository(client)

	row, err := client.Task.Create().
		SetLink("https://example.com/direct").
		SetGroupIDs([]int64{11}).
		Save(t.Context())
	if err != nil {
		t.Fatalf("create row directly: %v", err)
	}

	if err := repo.AddGroupToTask(row.ID, 22, 202); err != nil {
		t.Fatalf("AddGroupToTask: %v", err)
	}

	got, err := repo.FindTaskByLink("https://example.com/direct")
	if err != nil {
		t.Fatalf("FindTaskByLink: %v", err)
	}
	if !reflect.DeepEqual(got.GroupIDs, []int64{11, 22}) {
		t.Fatalf("unexpected GroupIDs %v", got.GroupIDs)
	}
	if !reflect.DeepEqual(got.StatusMessageIDs, map[int64]int{22: 202}) {
		t.Fatalf("unexpected StatusMessageIDs %v", got.StatusMessageIDs)
	}
}

func TestAddGroupToTask_UnknownTask(t *testing.T) {
	repo := repository.NewTaskRepository(newTestClient(t))

	if err := repo.AddGroupToTask(9999, 11, 101); err == nil {
		t.Fatal("expected error for unknown task id")
	}
}

func TestTaskRepository_ClosedClientErrors(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewTaskRepository(client)
	_ = client.Close()

	if got, err := repo.GetNextTask(); err == nil {
		t.Errorf("GetNextTask: expected error, got %+v", got)
	}
	if err := repo.MarkTaskInProgress(1); err == nil {
		t.Error("MarkTaskInProgress: expected error")
	}
	if err := repo.DeleteTask(1); err == nil {
		t.Error("DeleteTask: expected error")
	}
	if got, err := repo.FindTaskByLink("https://example.com/a"); err == nil {
		t.Errorf("FindTaskByLink: expected error, got %+v", got)
	}
	if err := repo.AddGroupToTask(1, 11, 101); err == nil {
		t.Error("AddGroupToTask: expected error")
	}
}
