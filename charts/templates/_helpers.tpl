{{/*
Render the auth.tokens list as YAML list items, each on its own line indented by
2 spaces (the config block is later indented a further 4 by `indent 4`, giving
the final 6-space alignment under `  tokens:`). Empty when no tokens are set.
*/}}
{{- define "bedrock-search.tokens" -}}
{{- range .Values.bedrockSearch.auth.tokens }}
  - {{ . | quote }}
{{- end }}
{{- end -}}
