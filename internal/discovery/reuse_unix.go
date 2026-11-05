//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package discovery

// TODO: SO_REUSEADDR + SO_REUSEPORT so several local instances can share UDP 9999.
