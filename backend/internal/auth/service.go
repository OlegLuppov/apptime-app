package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"apptime/backend/internal/store"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const AccessTTL = 24 * time.Hour
const RefreshTTL = 30 * 24 * time.Hour

var ErrInvalidInput = errors.New("invalid input")
var ErrUnauthorized = errors.New("invalid credentials or refresh token")

type Repository interface {
	Register(context.Context, *store.User, *store.RefreshSession) error
	FindUserByEmail(context.Context, string) (store.User, error)
	FindUserByID(context.Context, int64) (store.User, error)
	UpdateUserName(context.Context, int64, string) (store.User, error)
	UpdateUserProfile(context.Context, int64, string, string) (store.User, error)
	DeleteSession(context.Context, string) error
	CreateSession(context.Context, *store.RefreshSession) error
	RotateSession(context.Context, string, time.Time, *store.RefreshSession) (int64, error)
}

type Service struct {
	repo      Repository
	secret    []byte
	now       func() time.Time
	dummyHash []byte
}

type Tokens struct {
	Access  string
	Refresh string
}

// New creates an authentication service; the JWT secret must contain at least 32 bytes.
func New(repo Repository, secret []byte) (*Service, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT secret must contain at least 32 bytes")
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, secret: secret, now: time.Now, dummyHash: dummyHash}, nil
}

func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 {
		return "", ErrInvalidInput
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || !strings.Contains(email, "@") {
		return "", ErrInvalidInput
	}
	return email, nil
}

func validPassword(password string) bool { return len(password) >= 8 && len(password) <= 72 }

func validName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 100
}

// Register validates account data and creates a user with an initial session.
func (s *Service) Register(ctx context.Context, email, name, password string) (Tokens, error) {
	email, err := normalizeEmail(email)
	name = strings.TrimSpace(name)
	if err != nil || !validName(name) || !validPassword(password) {
		return Tokens{}, ErrInvalidInput
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Tokens{}, err
	}
	refresh, session, err := newRefresh(s.now())
	if err != nil {
		return Tokens{}, err
	}
	user := store.User{Email: email, Name: name, PasswordHash: string(passwordHash)}
	if err = s.repo.Register(ctx, &user, &session); err != nil {
		return Tokens{}, err
	}
	access, err := s.access(user.ID)
	return Tokens{Access: access, Refresh: refresh}, err
}

// Login authenticates credentials and issues access and refresh tokens.
func (s *Service) Login(ctx context.Context, email, password string) (Tokens, error) {
	email, err := normalizeEmail(email)
	if err != nil || !validPassword(password) {
		return Tokens{}, ErrUnauthorized
	}
	user, err := s.repo.FindUserByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) {
		// Keep password-check work comparable when the email is not registered.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return Tokens{}, ErrUnauthorized
	}
	if err != nil {
		return Tokens{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return Tokens{}, ErrUnauthorized
	}
	refresh, session, err := newRefresh(s.now())
	if err != nil {
		return Tokens{}, err
	}
	session.UserID = user.ID
	if err = s.repo.CreateSession(ctx, &session); err != nil {
		return Tokens{}, err
	}
	access, err := s.access(user.ID)
	return Tokens{Access: access, Refresh: refresh}, err
}

// Refresh consumes a valid refresh token and issues a replacement token pair.
func (s *Service) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(refresh)
	if err != nil || len(decoded) != 32 {
		return Tokens{}, ErrUnauthorized
	}
	newToken, session, err := newRefresh(s.now())
	if err != nil {
		return Tokens{}, err
	}
	userID, err := s.repo.RotateSession(ctx, hashToken(refresh), s.now(), &session)
	if errors.Is(err, store.ErrNotFound) {
		return Tokens{}, ErrUnauthorized
	}
	if err != nil {
		return Tokens{}, err
	}
	access, err := s.access(userID)
	return Tokens{Access: access, Refresh: newToken}, err
}

func (s *Service) access(userID int64) (string, error) {
	now := s.now()
	claims := jwt.RegisteredClaims{Subject: strconv.FormatInt(userID, 10), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(AccessTTL))}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

// VerifyAccess validates an access token and returns its user ID.
func (s *Service) VerifyAccess(token string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(token *jwt.Token) (any, error) {
		return s.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil || !parsed.Valid {
		return 0, ErrUnauthorized
	}
	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrUnauthorized
	}
	return id, nil
}

func newRefresh(now time.Time) (string, store.RefreshSession, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", store.RefreshSession{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes[:])
	return token, store.RefreshSession{TokenHash: hashToken(token), ExpiresAt: now.Add(RefreshTTL)}, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type Profile struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

// Profile returns the account associated with a valid access token.
func (s *Service) Profile(ctx context.Context, token string) (Profile, error) {
	id, err := s.VerifyAccess(token)
	if err != nil {
		return Profile{}, err
	}
	user, err := s.repo.FindUserByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Profile{}, ErrUnauthorized
	}
	if err != nil {
		return Profile{}, err
	}
	return Profile{Name: user.Name, Email: user.Email, AvatarURL: user.AvatarURL}, nil
}

// UpdateProfile changes the authenticated user's name and returns the profile.
func (s *Service) UpdateProfile(ctx context.Context, token, name string) (Profile, error) {
	id, err := s.VerifyAccess(token)
	if err != nil {
		return Profile{}, err
	}
	name = strings.TrimSpace(name)
	if !validName(name) {
		return Profile{}, ErrInvalidInput
	}
	user, err := s.repo.UpdateUserName(ctx, id, name)
	if errors.Is(err, store.ErrNotFound) {
		return Profile{}, ErrUnauthorized
	}
	if err != nil {
		return Profile{}, err
	}
	return Profile{Name: user.Name, Email: user.Email, AvatarURL: user.AvatarURL}, nil
}

// UpdateProfileAvatar changes the authenticated user's name and avatar URL.
func (s *Service) UpdateProfileAvatar(ctx context.Context, token, name, avatarURL string) (Profile, error) {
	id, err := s.VerifyAccess(token)
	if err != nil {
		return Profile{}, err
	}
	name = strings.TrimSpace(name)
	if !validName(name) {
		return Profile{}, ErrInvalidInput
	}
	user, err := s.repo.UpdateUserProfile(ctx, id, name, avatarURL)
	if errors.Is(err, store.ErrNotFound) {
		return Profile{}, ErrUnauthorized
	}
	if err != nil {
		return Profile{}, err
	}
	return Profile{Name: user.Name, Email: user.Email, AvatarURL: user.AvatarURL}, nil
}

// Logout revokes the refresh session; an empty token requires no action.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, hashToken(token))
}
