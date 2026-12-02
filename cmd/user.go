package main

import (
	"strings"

	"arupa/internal/auth"
	"arupa/internal/conf"
	"arupa/internal/errs"
)

func createOrUpdateUser(configPath, username, password string) error {
	if err := validateUserInput(username, password); err != nil {
		return err
	}
	if err := conf.LoadConfig(configPath); err != nil {
		return err
	}
	return createUser(username, password)
}

func validateUserInput(username, password string) error {
	if strings.TrimSpace(username) == "" {
		return errs.New(errs.KindInvalid, "cli.invalid_user", "username cannot be empty")
	}
	if password == "" {
		return errs.New(errs.KindInvalid, "cli.invalid_user", "password cannot be empty")
	}
	return nil
}

func createUser(username, password string) error {
	return auth.NewUser(strings.TrimSpace(username), password)
}
