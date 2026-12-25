package k8s

import (
	"context"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
)

// ResourceEvent is one Kubernetes Event attached to an object, shaped
// for the UI's Events table (Summary / Count / Age).
type ResourceEvent struct {
	Type      string `json:"type"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
	Source    string `json:"source,omitempty"`
	Count     int32  `json:"count"`
	FirstSeen string `json:"firstSeen,omitempty"`
	LastSeen  string `json:"lastSeen,omitempty"`
}

// ListResourceEvents lists the Events whose involvedObject matches
// kind/name. namespace scopes the search for namespaced objects; an
// empty namespace searches every namespace (cluster-scoped objects).
func (c *Client) ListResourceEvents(ctx context.Context, namespace, kind, name string) ([]ResourceEvent, error) {
	ctx = c.resolveContext(ctx)

	selector := fields.AndSelectors(
		fields.OneTermEqualSelector("involvedObject.name", name),
		fields.OneTermEqualSelector("involvedObject.kind", kind),
	)
	list, err := c.ClusterClient.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: selector.String(),
	})
	if err != nil {
		return nil, err
	}

	out := make([]ResourceEvent, 0, len(list.Items))
	for i := range list.Items {
		ev := &list.Items[i]
		if ev.InvolvedObject.Name != name || ev.InvolvedObject.Kind != kind {
			continue
		}
		if namespace != "" && ev.Namespace != namespace {
			continue
		}
		out = append(out, resourceEvent(ev))
	}
	// Newest first: the RFC3339 UTC strings sort lexicographically.
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out, nil
}

func resourceEvent(ev *corev1.Event) ResourceEvent {
	count := ev.Count
	if ev.Series != nil && ev.Series.Count > 0 {
		count = ev.Series.Count
	}
	if count == 0 {
		count = 1
	}

	first := ev.FirstTimestamp.Time
	last := ev.LastTimestamp.Time
	if t := ev.EventTime.Time; !t.IsZero() {
		if first.IsZero() {
			first = t
		}
		last = t
	}
	if ev.Series != nil && !ev.Series.LastObservedTime.Time.IsZero() {
		last = ev.Series.LastObservedTime.Time
	}
	if last.IsZero() {
		last = ev.CreationTimestamp.Time
	}
	if first.IsZero() {
		first = last
	}

	source := ev.Source.Component
	if source == "" {
		source = ev.ReportingController
	}

	return ResourceEvent{
		Type:      ev.Type,
		Reason:    ev.Reason,
		Message:   ev.Message,
		Source:    source,
		Count:     count,
		FirstSeen: formatEventTime(first),
		LastSeen:  formatEventTime(last),
	}
}

func formatEventTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
