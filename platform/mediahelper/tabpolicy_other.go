//go:build android || ios || nogpu || (!linux && !darwin && !windows) || (linux && !amd64 && !arm64)

package mediahelper

import "browser/platform/helper"

func TabPolicy() (*helper.Policy, error) { return &helper.Policy{}, nil }
