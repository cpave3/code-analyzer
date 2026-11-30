// Package tuple reads a launch's settings.
package tuple

import "strings"

// Launch is what an agent is started with.
type Launch struct {
	With map[string]string
	Off  string
}

// Start describes a launch.
func Start(l Launch, env []string) string {
	engram, paths := extras(l, env)
	return engram + "@" + paths
}

func extras(l Launch, env []string) (string, string) {
	engram := strings.TrimSpace(l.With["engram"])
	paths := strings.Join(env, ":")
	return engram, paths
}

// Size is a "WxH" text's parts, joined.
func Size(text string) string {
	w, h, _ := strings.Cut(text, "x")
	return w + " by " + h
}
