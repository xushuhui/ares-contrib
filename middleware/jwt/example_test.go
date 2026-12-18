package jwt

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Example_generateToken demonstrates how to generate JWT tokens
func Example_generateToken() {
	secret := []byte("your-secret-key")

	// MapClaims supports simple key-value claims.
	claims := map[string]any{
		"user_id": "123",
		"email":   "user@example.com",
		"exp":     time.Now().Add(time.Hour * 24).Unix(),
	}

	token, err := GenerateTokenWithDefaultClaims(secret, claims)
	if err != nil {
		panic(err)
	}

	fmt.Println("Generated token:", token)
}

// Example_generateTokenWithCustomClaims demonstrates generating tokens with custom claims
func Example_generateTokenWithCustomClaims() {
	secret := []byte("your-secret-key")

	type CustomClaims struct {
		UserID   string `json:"user_id"`
		Username string `json:"username"`
		Role     string `json:"role"`
		jwt.RegisteredClaims
	}

	claims := CustomClaims{
		UserID:   "123",
		Username: "john_doe",
		Role:     "admin",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    "my-app",
			Subject:   "user-auth",
		},
	}

	token, err := GenerateToken(secret, claims)
	if err != nil {
		panic(err)
	}

	fmt.Println("Generated token with custom claims:", token)
}

// Example_generateTokenWithCustomSigningMethod demonstrates generating tokens with custom signing method
func Example_generateTokenWithCustomSigningMethod() {
	secret := []byte("your-secret-key")

	claims := jwt.MapClaims{
		"user_id": "123",
		"exp":     time.Now().Add(time.Hour * 24).Unix(),
	}

	token, err := GenerateToken(secret, claims, WithSigningMethod(jwt.SigningMethodHS512))
	if err != nil {
		panic(err)
	}

	fmt.Println("Generated token with HS512:", token)
}

// Example_generateAndValidate shows how to issue a token for the JWT middleware.
func Example_generateAndValidate() {
	secret := []byte("your-secret-key")

	// Issue the token at login.
	claims := map[string]any{
		"user_id": "123",
		"exp":     time.Now().Add(time.Hour * 24).Unix(),
	}

	token, err := GenerateTokenWithDefaultClaims(secret, claims)
	if err != nil {
		panic(err)
	}

	fmt.Println("Generated token for authentication:", token)

	// Send the token as a Bearer credential in the Authorization header.
	// After validation, handlers can read claims with GetClaims.
}
