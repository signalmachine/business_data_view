package main

import (
	"flag"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPasswordHashing_BcryptFormat(t *testing.T) {
	password := "SecretAdminPassword123"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("failed to generate bcrypt hash: %v", err)
	}

	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil {
		t.Errorf("bcrypt verification failed for valid password: %v", err)
	}

	if err := bcrypt.CompareHashAndPassword(hash, []byte("WrongPassword")); err == nil {
		t.Errorf("expected bcrypt verification to fail for invalid password")
	}
}

func TestAdminCreateUserFlagSetParsing(t *testing.T) {
	fs := flag.NewFlagSet("create-user", flag.ContinueOnError)
	emailFlag := fs.String("email", "", "Email address")
	passwordFlag := fs.String("password", "", "Password")
	nameFlag := fs.String("name", "", "Full name")
	adminFlag := fs.Bool("admin", false, "Set admin privileges")

	args := []string{"--email=admin@enterprise.com", "--password=SuperSecret123", "--name=Admin User", "--admin"}
	if err := fs.Parse(args); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	if *emailFlag != "admin@enterprise.com" {
		t.Errorf("expected email 'admin@enterprise.com', got %q", *emailFlag)
	}
	if *passwordFlag != "SuperSecret123" {
		t.Errorf("expected password 'SuperSecret123', got %q", *passwordFlag)
	}
	if *nameFlag != "Admin User" {
		t.Errorf("expected name 'Admin User', got %q", *nameFlag)
	}
	if !*adminFlag {
		t.Errorf("expected admin flag to be true")
	}
}

func TestAdminCreateConnectorKeyFlagSetParsing(t *testing.T) {
	fs := flag.NewFlagSet("create-connector-key", flag.ContinueOnError)
	emailFlag := fs.String("email", "", "Email address")
	companyIDFlag := fs.String("company-id", "", "Company UUID")

	args := []string{"--email=owner@enterprise.com", "--company-id=a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11"}
	if err := fs.Parse(args); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	if *emailFlag != "owner@enterprise.com" {
		t.Errorf("expected email 'owner@enterprise.com', got %q", *emailFlag)
	}
	if *companyIDFlag != "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11" {
		t.Errorf("expected company-id 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', got %q", *companyIDFlag)
	}
}

func TestAdminMigrateForceFlagSetParsing(t *testing.T) {
	fs := flag.NewFlagSet("migrate-force", flag.ContinueOnError)
	versionFlag := fs.Int("version", -1, "Version number")

	args := []string{"--version=9"}
	if err := fs.Parse(args); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	if *versionFlag != 9 {
		t.Errorf("expected version 9, got %d", *versionFlag)
	}
}


