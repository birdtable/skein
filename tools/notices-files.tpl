{{ range . }}{{ .LicensePath }}|{{ .Name }} {{ .Version }}
{{ end }}