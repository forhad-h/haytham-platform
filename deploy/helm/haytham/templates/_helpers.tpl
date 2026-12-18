{{- define "haytham.labels" -}}
app.kubernetes.io/name: haytham-orchestrator
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/part-of: haytham
{{- end }}

{{- define "haytham.selector" -}}
app.kubernetes.io/name: haytham-orchestrator
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
