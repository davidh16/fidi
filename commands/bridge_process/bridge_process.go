package bridge_process

import "context"

// StopRunningBridge stops the bridge that runs on this computer, and returns when it stopped.
type StopRunningBridge func(ctx context.Context) error
