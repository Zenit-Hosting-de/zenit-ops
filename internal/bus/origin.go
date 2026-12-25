package bus

import "context"

// DataKeyAutomationOrigin is the Event.Data key listing the automation task IDs that (transitively)
// caused an event. Event-driven automations use it to never re-trigger themselves in an endless loop.
const DataKeyAutomationOrigin = "automationOrigin"

type automationOriginKey struct{}

// WithAutomationOrigin attaches the IDs of the automation tasks that caused the current work to ctx.
func WithAutomationOrigin(ctx context.Context, taskIDs []string) context.Context {
	if len(taskIDs) == 0 {
		return ctx
	}
	return context.WithValue(ctx, automationOriginKey{}, append([]string(nil), taskIDs...))
}

// AutomationOriginFrom returns the automation task IDs attached to ctx (nil for user-initiated work).
func AutomationOriginFrom(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	ids, _ := ctx.Value(automationOriginKey{}).([]string)
	return append([]string(nil), ids...)
}
