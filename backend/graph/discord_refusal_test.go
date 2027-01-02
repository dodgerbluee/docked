package graph

import (
	"strings"
	"testing"
)

func TestDiscordRefusalSaysWhatToDo(t *testing.T) {
	for status, want := range map[int]string{
		401: "does not know this webhook",
		404: "does not know this webhook",
		429: "Try again in a minute",
		500: "error 500",
	} {
		if err := discordRefusal(status); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v, want %q", status, err, want)
		}
	}
	if err := discordRefusal(204); err != nil {
		t.Errorf("204: %v", err)
	}
}
