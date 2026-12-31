// Package platform holds the technical building blocks shared by every module.
package platform

import "time"

// Clock gives the current time. It is injected so that time-based rules can be tested.
type Clock interface{ Now() time.Time }

// SystemClock is the real clock, in UTC and at PostgreSQL's precision.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
