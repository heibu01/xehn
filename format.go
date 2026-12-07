package main

import "strconv"

// itoa formats an integer for log and UI strings. It lives in a
// platform-independent file because connect.go uses it on every OS;
// defining it in the Windows GUI file broke Linux/macOS builds.
func itoa(v int64) string { return strconv.FormatInt(v, 10) }
