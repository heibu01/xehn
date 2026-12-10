//go:build !windows

package main

// The host-resolver guard exists because Windows binds DNS client sockets to
// the physical adapter, so UDP/53 can miss the TUN entirely. Linux has no
// equivalent per-interface DNS client: TUN lookups are hijacked by mihomo and
// the system resolver is left alone, so there is nothing to guard or restore.

func guardHostDNS(_ string) {}

func restoreHostDNS() {}

func dnsGuardSummary() string { return "" }

// dnsGuardPath is the Windows guard's on-disk record; there is none here.
func dnsGuardPath() string { return "" }
