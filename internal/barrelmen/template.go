package barrelmen

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// Message templates: each barrelman instance may define a Go
// text/template (config key "template", edited in Settings →
// Barrelmen) rendered host-side against the alert before delivery;
// the rendered text replaces Alert.Body. Template data is the
// model.Alert value ({{ .Title }}, {{ .Body }}, {{ .Severity }},
// {{ .Event }}, {{ .ClusterName }}, {{ .ClusterID }}, {{ .JobID }},
// {{ .Action }}, {{ .Error }}, {{ .Timestamp }}, {{ .LabelsKey }}).
// Only the small function set below is available.

const maxRenderedTemplateBytes = 1 << 20

var templateFuncs = template.FuncMap{
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	"trim":  strings.TrimSpace,
	"quote": func(v any) string { return strconv.Quote(fmt.Sprint(v)) },
	"join":  func(sep string, list []string) string { return strings.Join(list, sep) },
	"title": titleCase,
	"default": func(def, given any) any {
		if given == nil || fmt.Sprint(given) == "" {
			return def
		}
		return given
	},
}

func titleCase(s string) string {
	var b strings.Builder
	nextUpper := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			b.WriteRune(r)
			nextUpper = true
			continue
		}
		if nextUpper {
			b.WriteRune(unicode.ToUpper(r))
			nextUpper = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseBarrelmanTemplate validates a message template without
// rendering it (settings-save validation).
func ParseBarrelmanTemplate(text string) error {
	_, err := template.New("barrelman").Funcs(templateFuncs).Parse(text)
	return err
}

// RenderBarrelmanTemplate renders text against alert.
func RenderBarrelmanTemplate(text string, alert model.Alert) (string, error) {
	tpl, err := template.New("barrelman").Funcs(templateFuncs).Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, alert); err != nil {
		return "", err
	}
	if buf.Len() > maxRenderedTemplateBytes {
		return "", fmt.Errorf("rendered template exceeds %d bytes", maxRenderedTemplateBytes)
	}
	return buf.String(), nil
}
