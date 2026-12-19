//go:build !linux && !darwin && !windows

package collector

import "context"

func readBattery(context.Context) *Battery { return nil }
