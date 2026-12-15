package service

import "org-portal/internal/service/auth"

// Sign-in, registration, sessions and multi-factor authentication.
type AuthService = auth.Service

var (
	NewAuthService = auth.New

	ErrSessionExpired = auth.ErrSessionExpired
	ErrUsernameTaken  = auth.ErrUsernameTaken
	ErrEmailTaken     = auth.ErrEmailTaken
)
