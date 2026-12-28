package library

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"
)

func TestAppSecretRepository(t *testing.T) {
	db := openTestDB(t)
	repo := NewAppSecretRepository(db)
	ctx := context.Background()
	name := fmt.Sprintf("test.%d", time.Now().UnixNano()) // reruns share the database
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM app_secrets WHERE name = $1`, name) })

	if got, err := repo.AppSecret(ctx, name); got != nil || err != nil {
		t.Fatalf("none stored = %+v, %v", got, err)
	}
	if err := repo.DeleteAppSecret(ctx, name); err != nil {
		t.Errorf("deleting none = %v", err)
	}
	first, err := repo.PutAppSecret(ctx, name, []byte{1, 0, 255})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.PutAppSecret(ctx, name, []byte{2, 0, 254})
	if err != nil || !second.After(first) {
		t.Errorf("replaced at %v after %v, %v", second, first, err)
	}
	got, err := repo.AppSecret(ctx, name)
	if err != nil || got == nil || !bytes.Equal(got.Sealed, []byte{2, 0, 254}) || !got.UpdatedAt.Equal(second) {
		t.Errorf("AppSecret = %+v, %v", got, err)
	}
	if err := repo.DeleteAppSecret(ctx, name); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.AppSecret(ctx, name); got != nil || err != nil {
		t.Errorf("after the delete = %+v, %v", got, err)
	}
}
