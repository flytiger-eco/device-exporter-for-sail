{{/*
Expand the name of the chart.
*/}}
{{- define "device-exporter-for-sail.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Release-scoped name for namespaced resources (DaemonSet, Service,
ServiceAccount). When the release name already contains the chart name (the
documented `helm install device-exporter-for-sail ...`), the release name is
used as-is so resource names stay stable for the common install.
*/}}
{{- define "device-exporter-for-sail.fullname" -}}
{{- $name := include "device-exporter-for-sail.name" . -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{/*
Name for cluster-scoped resources (ClusterRole/ClusterRoleBinding). Helm
release names are only unique within a namespace, so the namespace is
appended to keep multi-release / multi-namespace installs from colliding.
DNS-1123 subdomain (the API limit for these kinds is 253 chars); release names
are <= 53 chars and namespaces <= 63 chars, so the namespace suffix is never
truncated away in practice.
*/}}
{{- define "device-exporter-for-sail.clusterScopedName" -}}
{{- printf "%s-%s" (include "device-exporter-for-sail.fullname" .) .Release.Namespace | trunc 253 | trimSuffix "-" -}}
{{- end }}

{{/*
Common labels.
*/}}
{{- define "device-exporter-for-sail.labels" -}}
app.kubernetes.io/name: {{ include "device-exporter-for-sail.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end }}

{{/*
Selector labels.
*/}}
{{- define "device-exporter-for-sail.selectorLabels" -}}
app.kubernetes.io/name: {{ include "device-exporter-for-sail.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Service account name. When create=false an explicit existing ServiceAccount
name is required: never fall back to "default", which would silently bind the
pod-read ClusterRoleBinding to the namespace's default ServiceAccount.
*/}}
{{- define "device-exporter-for-sail.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "device-exporter-for-sail.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- required "serviceAccount.name is required when serviceAccount.create=false: set it to the name of an existing ServiceAccount (the chart never binds to the 'default' ServiceAccount)" .Values.serviceAccount.name -}}
{{- end -}}
{{- end }}

{{/*
Whether pod mapping is enabled. Mirrors the exporter's env parsing (1/true/
yes/on are truthy). toString normalizes Helm --set booleans and quoted
strings alike, so a literal "false" is never treated as truthy.
*/}}
{{- define "device-exporter-for-sail.podMappingEnabled" -}}
{{- $v := toString .Values.exporter.enablePodMapping | lower -}}
{{- or (eq $v "true") (eq $v "1") (eq $v "yes") (eq $v "on") -}}
{{- end }}

{{/*
bundledInImage normalized to a boolean string so a quoted "false" is not treated
as truthy (mirrors podMappingEnabled). Consumers compare against "true".
*/}}
{{- define "device-exporter-for-sail.bundledInImage" -}}
{{- $v := toString .Values.runtimeLibraries.bundledInImage | lower -}}
{{- or (eq $v "true") (eq $v "1") (eq $v "yes") (eq $v "on") -}}
{{- end }}

{{/*
LD_LIBRARY_PATH assembled from the configured runtime-library mounts.
*/}}
{{- define "device-exporter-for-sail.ldLibraryPath" -}}
{{- if .Values.runtimeLibraries.ldLibraryPath }}
{{- .Values.runtimeLibraries.ldLibraryPath }}
{{- else }}
{{- $paths := list }}
{{- if and .Values.runtimeLibraries.sdkHostPath (ne (include "device-exporter-for-sail.bundledInImage" .) "true") }}
{{- $paths = append $paths .Values.runtimeLibraries.sdkMountPath }}
{{- end }}
{{- join ":" $paths }}
{{- end }}
{{- end }}

{{/*
Stack-level node placement contract.

An umbrella chart may set global.nodeSelector (map) and
global.nodeAffinity.matchExpressions (list); Helm propagates them to every
subchart as .Values.global. Final placement = builtin ∧ global ∧ local:
component-builtin constraints stay intact, globals merge in, and local values
win key conflicts. ignoreGlobalNodePlacement=true opts the component out of
the globals entirely.
*/}}

{{- define "device-exporter-for-sail.stackNodeSelector" -}}
{{- $local := .Values.nodeSelector | default dict -}}
{{- $global := dict -}}
{{- if and (not .Values.ignoreGlobalNodePlacement) .Values.global -}}
{{- $global = .Values.global.nodeSelector | default dict -}}
{{- end -}}
{{- $merged := mergeOverwrite (deepCopy $global) $local -}}
{{- if $merged }}{{ toYaml $merged }}{{ end -}}
{{- end -}}

{{- define "device-exporter-for-sail.stackNodeAffinityExprs" -}}
{{- if and (not .Values.ignoreGlobalNodePlacement) .Values.global .Values.global.nodeAffinity -}}
{{- $exprs := .Values.global.nodeAffinity.matchExpressions | default list -}}
{{- if $exprs }}{{ toYaml $exprs }}{{ end -}}
{{- end -}}
{{- end -}}

{{/*
stackAffinity renders the nodeAffinity content (the body under
`affinity.nodeAffinity:`): the values-driven sailNodeAffinity with any
global matchExpressions appended into every nodeSelectorTerm. When
sailNodeAffinity is empty but globals provide expressions, a single term is
created from them.
*/}}
{{- define "device-exporter-for-sail.stackAffinity" -}}
{{- $exprs := list -}}
{{- if and (not .Values.ignoreGlobalNodePlacement) .Values.global .Values.global.nodeAffinity -}}
{{- $exprs = .Values.global.nodeAffinity.matchExpressions | default list -}}
{{- end -}}
{{- $local := .Values.sailNodeAffinity | default dict | deepCopy -}}
{{- if $exprs -}}
{{- $terms := dig "requiredDuringSchedulingIgnoredDuringExecution" "nodeSelectorTerms" list $local -}}
{{- if $terms -}}
{{- range $term := $terms -}}
{{- $_ := set $term "matchExpressions" (concat ($term.matchExpressions | default list) $exprs) -}}
{{- end -}}
{{- else -}}
{{- $local = dict "requiredDuringSchedulingIgnoredDuringExecution" (dict "nodeSelectorTerms" (list (dict "matchExpressions" $exprs))) -}}
{{- end -}}
{{- end -}}
{{- if $local }}{{ toYaml $local }}{{ end -}}
{{- end -}}
