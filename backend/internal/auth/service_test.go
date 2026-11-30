package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"apptime/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

type memoryRepo struct {
	mu       sync.Mutex
	users    map[string]store.User
	sessions map[string]store.RefreshSession
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{users: map[string]store.User{}, sessions: map[string]store.RefreshSession{}}
}
func (r *memoryRepo) Register(_ context.Context, user *store.User, session *store.RefreshSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[user.Email]; ok {
		return store.ErrDuplicateEmail
	}
	user.ID = int64(len(r.users) + 1)
	session.UserID = user.ID
	r.users[user.Email] = *user
	r.sessions[session.TokenHash] = *session
	return nil
}
func (r *memoryRepo) FindUserByEmail(_ context.Context, email string) (store.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	user, ok := r.users[email]
	if !ok {
		return user, store.ErrNotFound
	}
	return user, nil
}
func (r *memoryRepo) FindUserByID(_ context.Context, id int64) (store.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, user := range r.users {
		if user.ID == id {
			return user, nil
		}
	}
	return store.User{}, store.ErrNotFound
}
func (r *memoryRepo) UpdateUserName(_ context.Context, id int64, name string) (store.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for email, user := range r.users {
		if user.ID == id {
			user.Name = name
			r.users[email] = user
			return user, nil
		}
	}
	return store.User{}, store.ErrNotFound
}

func (r *memoryRepo) UpdateUserProfile(_ context.Context, id int64, name, avatarURL string) (store.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for email, user := range r.users {
		if user.ID == id {
			user.Name = name
			user.AvatarURL = avatarURL
			r.users[email] = user
			return user, nil
		}
	}
	return store.User{}, store.ErrNotFound
}

func TestUpdateProfile(t *testing.T) {
	svc, repo := testService(t)
	ctx := context.Background()
	tokens, err := svc.Register(ctx, "alice@example.com", "Alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{" ", strings.Repeat("я", 101), string([]byte{0xff})} {
		if _, err := svc.UpdateProfile(ctx, tokens.Access, name); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid name %q: %v", name, err)
		}
	}
	if _, err := svc.UpdateProfile(ctx, "invalid", "Name"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("invalid token: %v", err)
	}
	profile, err := svc.UpdateProfile(ctx, tokens.Access, "Алиса")
	if err != nil || profile.Name != "Алиса" || profile.Email != "alice@example.com" {
		t.Fatalf("update: %+v %v", profile, err)
	}
	profile, err = svc.Profile(ctx, tokens.Access)
	if err != nil || profile.Name != "Алиса" || repo.users["alice@example.com"].Name != "Алиса" {
		t.Fatalf("stored profile: %+v %v", profile, err)
	}
	for _, name := range []string{"Олег Л", " Новое", "Новое "} {
		profile, err = svc.UpdateProfile(ctx, tokens.Access, name)
		if err != nil || profile.Name != strings.TrimSpace(name) {
			t.Fatalf("update with space: %+v %v", profile, err)
		}
		profile, err = svc.Profile(ctx, tokens.Access)
		if err != nil || profile.Name != strings.TrimSpace(name) || repo.users["alice@example.com"].Name != strings.TrimSpace(name) {
			t.Fatalf("stored name after update with space: %+v %v", profile, err)
		}
	}
	delete(repo.users, "alice@example.com")
	if _, err := svc.UpdateProfile(ctx, tokens.Access, "Name"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("deleted user: %v", err)
	}
}
func (r *memoryRepo) DeleteSession(_ context.Context, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, hash)
	return nil
}
func (r *memoryRepo) CreateSession(_ context.Context, session *store.RefreshSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[session.TokenHash] = *session
	return nil
}
func (r *memoryRepo) RotateSession(_ context.Context, hash string, now time.Time, session *store.RefreshSession) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.sessions[hash]
	if !ok || !old.ExpiresAt.After(now) {
		return 0, store.ErrNotFound
	}
	delete(r.sessions, hash)
	session.UserID = old.UserID
	r.sessions[session.TokenHash] = *session
	return old.UserID, nil
}

func testService(t *testing.T) (*Service, *memoryRepo) {
	t.Helper()
	repo := newMemoryRepo()
	svc, err := New(repo, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	return svc, repo
}

func TestRegisterLoginAndAccess(t *testing.T) {
	svc, repo := testService(t)
	ctx := context.Background()
	for _, input := range []struct{ email, name, password string }{
		{"bad", "Name", "password1"}, {"a@example.com", " ", "password1"}, {"a@example.com", "Name", "short"}, {"a@example.com", "Name", strings.Repeat("x", 73)},
	} {
		if _, err := svc.Register(ctx, input.email, input.name, input.password); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid input accepted: %+v, %v", input, err)
		}
	}
	tokens, err := svc.Register(ctx, "  TEST@Example.com ", "  Alice  ", "password1")
	if err != nil {
		t.Fatal(err)
	}
	user := repo.users["test@example.com"]
	if user.Name != "Alice" || user.PasswordHash == "password1" || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("password1")) != nil {
		t.Fatal("user data or password hash is incorrect")
	}
	if _, ok := repo.sessions[tokens.Refresh]; ok {
		t.Fatal("stored raw refresh token")
	}
	if _, ok := repo.sessions[hashToken(tokens.Refresh)]; !ok {
		t.Fatal("refresh token hash not stored")
	}
	if _, err := svc.Register(ctx, "test@example.com", "Alice", "password1"); !errors.Is(err, store.ErrDuplicateEmail) {
		t.Fatalf("duplicate: %v", err)
	}
	for _, credentials := range [][2]string{{"test@example.com", "wrongpass"}, {"missing@example.com", "password1"}, {"bad", "password1"}} {
		if _, err := svc.Login(ctx, credentials[0], credentials[1]); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("login should fail: %v", err)
		}
	}
	login, err := svc.Login(ctx, "TEST@example.com", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if login.Refresh == tokens.Refresh {
		t.Fatal("sessions share a refresh token")
	}
	id, err := svc.VerifyAccess(login.Access)
	if err != nil || id != user.ID {
		t.Fatalf("verify: %d, %v", id, err)
	}
	other, _ := New(newMemoryRepo(), []byte("another-secret-at-least-32-bytes-long"))
	if _, err := other.VerifyAccess(login.Access); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("accepted different signing key")
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) }
	if _, err := svc.VerifyAccess(login.Access); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("accepted expired access token")
	}
}

func TestRefreshRotationAndExpiration(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	tokens, err := svc.Register(ctx, "test@example.com", "Alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	successes := make(chan Tokens, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := svc.Refresh(ctx, tokens.Refresh)
			results <- err
			if err == nil {
				successes <- next
			}
		}()
	}
	wg.Wait()
	close(results)
	close(successes)
	count := 0
	for err := range results {
		if err == nil {
			count++
		} else if !errors.Is(err, ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("successful rotations: %d", count)
	}
	next := <-successes
	if next.Refresh == tokens.Refresh {
		t.Fatal("refresh token was not rotated")
	}
	if _, err := svc.Refresh(ctx, tokens.Refresh); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("replay: %v", err)
	}
	if _, err := svc.Refresh(ctx, "invalid"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("invalid: %v", err)
	}
	svc.now = func() time.Time { return time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC) }
	if _, err := svc.Refresh(ctx, next.Refresh); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired: %v", err)
	}
}

func TestProfileAndLogout(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	tokens, err := svc.Register(ctx, "alice@example.com", "Alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := svc.Profile(ctx, tokens.Access)
	if err != nil || profile.Name != "Alice" || profile.Email != "alice@example.com" {
		t.Fatalf("profile: %+v %v", profile, err)
	}
	if _, err := svc.Profile(ctx, "invalid"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("invalid token: %v", err)
	}
	if err := svc.Logout(ctx, tokens.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, tokens.Refresh); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("refresh after logout: %v", err)
	}
}
