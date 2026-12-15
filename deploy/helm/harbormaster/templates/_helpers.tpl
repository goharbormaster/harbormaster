{{/*
Expand the name of the chart.
*/}}
{{- define "harbormaster.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "harbormaster.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Common labels.
*/}}
{{- define "harbormaster.labels" -}}
helm.sh/chart: {{ include "harbormaster.chart" . }}
app.kubernetes.io/name: {{ include "harbormaster.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "harbormaster.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Selector labels.
*/}}
{{- define "harbormaster.selectorLabels" -}}
app.kubernetes.io/name: {{ include "harbormaster.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
ServiceAccount name.
*/}}
{{- define "harbormaster.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "harbormaster.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Secret name (existing or generated).
*/}}
{{- define "harbormaster.secretName" -}}
{{- .Values.existingSecret | default (include "harbormaster.fullname" .) }}
{{- end }}

{{/*
Initial admin secret name (generated admin credentials).
*/}}
{{- define "harbormaster.initialAdminSecretName" -}}
{{- printf "%s-initial-admin-secret" (include "harbormaster.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Whether the chart generates the initial admin secret: no external
secret, no user-supplied password, and generation enabled. Prints
"true" or nothing.
*/}}
{{- define "harbormaster.generateInitialAdmin" -}}
{{- if and (not .Values.existingSecret) (not .Values.secrets.authPassword) .Values.admin.generatePassword }}true{{ end -}}
{{- end }}
