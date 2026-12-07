//go:build !windows

package main

import "fmt"

// Non-Windows builds have no GUI translation table; Chinese is the source
// language, so strings pass through unchanged. The Windows GUI provides the
// real tr/trf in gui_i18n_windows.go. Without these, cross-platform files
// that call tr (vpngate.go, version.go) do not compile off Windows.
var uiLang = langZH

func tr(s string) string { return s }

func trf(format string, args ...any) string { return fmt.Sprintf(format, args...) }
