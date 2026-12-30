#!/usr/bin/env python3
"""Structural render gate for the device-exporter-for-sail deploy artifacts.

Replaces grep-based CI assertions: renders the Helm chart for a matrix of
releases/values with `helm template`, parses the rendered YAML, and asserts the
deploy invariants structurally (service-account binding never "default",
release-scoped cluster names, pod-read RBAC gated on pod mapping, SDK host path
required, SAIL node scheduling, per-node scraping). Also parses the standalone
manifests and checks the run.sh entry point. Exits non-zero on any failure.

Usage: helm-render-checks.py [CHART_DIR] [INSTALL_DIR] [RUN_SH]
Requires: helm on PATH and PyYAML.
"""
import re
import subprocess
import sys

import yaml

CHART = sys.argv[1] if len(sys.argv) > 1 else "install/device-exporter-for-sail"
INSTALL = sys.argv[2] if len(sys.argv) > 2 else "install"
RUN_SH = sys.argv[3] if len(sys.argv) > 3 else "run.sh"

FAILURES = []
DNS_SUBDOMAIN = re.compile(
    r"^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$"
)


def check(cond, msg):
    print(("  ok   " if cond else "  FAIL ") + msg)
    if not cond:
        FAILURES.append(msg)


def render(release, ns="kube-system", sets=(), string_sets=()):
    cmd = ["helm", "template", release, CHART, "--namespace", ns]
    for s in sets:
        cmd += ["--set", s]
    for s in string_sets:
        cmd += ["--set-string", s]
    return subprocess.run(cmd, capture_output=True, text=True)


def render_ok(release, **kw):
    p = render(release, **kw)
    if p.returncode != 0:
        sys.stderr.write(p.stdout + p.stderr)
        raise SystemExit(f"helm template unexpectedly failed for release {release!r}")
    return [d for d in yaml.safe_load_all(p.stdout) if d]


def render_must_fail(release, fragment, **kw):
    p = render(release, **kw)
    check(p.returncode != 0, f"{release}: render fails closed as required")
    check(
        fragment in p.stderr + p.stdout,
        f"{release}: failure message is actionable (mentions {fragment!r})",
    )


def kinds(docs, kind):
    return [d for d in docs if d.get("kind") == kind]


def one(docs, kind):
    xs = kinds(docs, kind)
    if len(xs) != 1:
        raise SystemExit(f"expected exactly one {kind}, got {len(xs)}")
    return xs[0]


def pod_spec(docs):
    return one(docs, "DaemonSet")["spec"]["template"]["spec"]


def container(docs):
    return pod_spec(docs)["containers"][0]


def env_value(docs, name):
    for e in container(docs).get("env", []):
        if e["name"] == name:
            return e.get("value")
    return None


def has_pods_get(docs):
    for d in docs:
        for r in d.get("rules") or []:
            if "pods" in (r.get("resources") or []) and "get" in (r.get("verbs") or []):
                return True
    return False


def assert_binding(docs, release, ns, expected_sa):
    """The pod-read binding must target the intended SA, never 'default'."""
    cr = one(docs, "ClusterRole")
    crb = one(docs, "ClusterRoleBinding")
    check(
        cr["rules"] == [{"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]}],
        f"{release}: ClusterRole grants only targeted pods get",
    )
    subj = crb["subjects"]
    check(len(subj) == 1, f"{release}: binding has exactly one subject")
    s = subj[0]
    check(s["kind"] == "ServiceAccount", f"{release}: subject is a ServiceAccount")
    check(s["name"] == expected_sa, f"{release}: subject name is {expected_sa!r}")
    check(s["name"] != "default", f"{release}: binding never targets 'default' SA")
    check(s["namespace"] == ns, f"{release}: subject namespace is {ns!r}")
    check(
        crb["roleRef"]["name"] == cr["metadata"]["name"],
        f"{release}: roleRef matches the ClusterRole name",
    )
    for d in (cr, crb):
        n = d["metadata"]["name"]
        check(
            release in n and ns in n,
            f"{release}: cluster-scoped name {n!r} embeds release and namespace",
        )
        check(
            bool(DNS_SUBDOMAIN.match(n)) and len(n) <= 253,
            f"{release}: cluster-scoped name {n!r} is a valid DNS subdomain",
        )


def assert_sail_scheduling(docs, label):
    spec = pod_spec(docs)
    terms = (
        spec.get("affinity", {})
        .get("nodeAffinity", {})
        .get("requiredDuringSchedulingIgnoredDuringExecution", {})
        .get("nodeSelectorTerms", [])
    )
    keys = {
        e["key"]
        for t in terms
        for e in t.get("matchExpressions", [])
    }
    check(
        "t-head.cn/ppu.schedule" in keys and "t-head.cn/ppu_name" in keys,
        f"{label}: required SAIL node affinity present (ppu.schedule / ppu_name)",
    )
    tols = spec.get("tolerations", [])
    check(bool(tols), f"{label}: tolerations present")
    check(
        all(t.get("key") for t in tols),
        f"{label}: tolerations are scoped to taint keys (no blanket Exists)",
    )


def assert_sdk_mount(docs, label, host_path, mount_path):
    c = container(docs)
    check(
        env_value(docs, "LD_LIBRARY_PATH") == mount_path,
        f"{label}: LD_LIBRARY_PATH points at the SDK mount",
    )
    mounts = {m["name"]: m for m in c.get("volumeMounts", [])}
    check(
        mounts.get("sdk-lib", {}).get("mountPath") == mount_path
        and mounts["sdk-lib"].get("readOnly") is True,
        f"{label}: sdk-lib mounted read-only at {mount_path}",
    )
    vols = {v["name"]: v for v in pod_spec(docs).get("volumes", [])}
    check(
        vols.get("sdk-lib", {}).get("hostPath", {}).get("path") == host_path,
        f"{label}: sdk-lib hostPath is {host_path}",
    )


def assert_hardening(docs, label, mapping_enabled):
    spec = pod_spec(docs)
    sc = container(docs).get("securityContext", {})
    check(sc.get("readOnlyRootFilesystem") is True, f"{label}: readOnlyRootFilesystem")
    check(
        sc.get("seccompProfile", {}).get("type") == "RuntimeDefault",
        f"{label}: seccompProfile RuntimeDefault",
    )
    check(
        spec.get("automountServiceAccountToken") is mapping_enabled,
        f"{label}: automountServiceAccountToken is {mapping_enabled} (pod mapping)",
    )


print("== SDK host path is required (fail closed) ==")
render_must_fail(
    "sdk-empty", "runtimeLibraries.sdkHostPath", sets=["runtimeLibraries.sdkHostPath="]
)
render_must_fail(
    "sdk-relative",
    "absolute path",
    sets=["runtimeLibraries.sdkHostPath=relative/lib"],
)

print("== baseline: default render (release name == chart name) ==")
base = render_ok("device-exporter-for-sail")
check(
    one(base, "DaemonSet")["metadata"]["name"] == "device-exporter-for-sail",
    "baseline: DaemonSet name stable for the documented install",
)
sa = one(base, "ServiceAccount")["metadata"]["name"]
assert_binding(base, "device-exporter-for-sail", "kube-system", sa)
assert_sail_scheduling(base, "baseline")
assert_sdk_mount(
    base,
    "baseline",
    "/usr/local/SAIL_SDK/targets/x86_64-linux/lib",
    "/opt/ppu-sdk/lib",
)
assert_hardening(base, "baseline", True)
check(not kinds(base, "Service"), "baseline: Service disabled by default")
check(env_value(base, "EXPORTER_ENABLE_POD_MAPPING") == "true", "baseline: mapping on")

print("== create=false requires an explicit existing SA ==")
reuse = render_ok(
    "reuse", sets=["serviceAccount.create=false", "serviceAccount.name=existing-sa"]
)
check(not kinds(reuse, "ServiceAccount"), "reuse: no ServiceAccount created")
assert_binding(reuse, "reuse", "kube-system", "existing-sa")
check(
    pod_spec(reuse)["serviceAccountName"] == "existing-sa",
    "reuse: pod uses the existing ServiceAccount",
)
render_must_fail(
    "reuse-empty", "serviceAccount.name", sets=["serviceAccount.create=false"]
)

print("== pod-read RBAC gated on pod mapping ==")
for label, sets, string_sets, enabled in [
    ("map-off-bool", ["exporter.enablePodMapping=false"], [], False),
    ("map-off-str", [], ["exporter.enablePodMapping=false"], False),
    ("map-off-zero", [], ["exporter.enablePodMapping=0"], False),
    ("map-on-str", [], ["exporter.enablePodMapping=true"], True),
    ("map-on-on", [], ["exporter.enablePodMapping=on"], True),
]:
    docs = render_ok(label, sets=sets, string_sets=string_sets)
    if enabled:
        assert_binding(docs, label, "kube-system", one(docs, "ServiceAccount")["metadata"]["name"])
        assert_hardening(docs, label, True)
    else:
        check(
            not kinds(docs, "ClusterRole") and not kinds(docs, "ClusterRoleBinding"),
            f"{label}: no pod-read ClusterRole/Binding rendered",
        )
        check(not has_pods_get(docs), f"{label}: no pods get rule anywhere")
        assert_hardening(docs, label, False)
    check(
        env_value(docs, "EXPORTER_ENABLE_POD_MAPPING") is not None,
        f"{label}: mapping env rendered",
    )

print("== multi-release / multi-namespace collision test ==")
renders = {
    ("alpha", "kube-system"): render_ok("alpha", ns="kube-system"),
    ("beta", "kube-system"): render_ok("beta", ns="kube-system"),
    ("alpha", "monitoring"): render_ok("alpha", ns="monitoring"),
}
CLUSTER_SCOPED = {"ClusterRole", "ClusterRoleBinding"}
cluster_names = []
all_names = []
for (release, ns), docs in renders.items():
    for d in docs:
        kind = d["kind"]
        name = d["metadata"]["name"]
        # helm template leaves metadata.namespace unset on namespaced objects;
        # the effective namespace is the release namespace.
        eff_ns = None if kind in CLUSTER_SCOPED else ns
        if kind in CLUSTER_SCOPED:
            cluster_names.append((release, ns, kind, name))
            check(
                release in name and ns in name,
                f"{release}/{ns}: {kind} name {name!r} is release+namespace scoped",
            )
        all_names.append((kind, name, eff_ns))
check(
    len({(k, n) for _, _, k, n in cluster_names}) == len(cluster_names),
    "multi-release: cluster-scoped names never collide across releases/namespaces",
)
check(
    len(set(all_names)) == len(all_names),
    "multi-release: no resource (kind/name/namespace) collides across releases",
)

print("== optional Service, headless option ==")
svc = one(render_ok("svc", sets=["service.enabled=true"]), "Service")
check(svc["spec"]["type"] == "ClusterIP", "svc: optional ClusterIP Service renders")
headless = one(
    render_ok("svc-headless", sets=["service.enabled=true", "service.headless=true"]),
    "Service",
)
check(headless["spec"].get("clusterIP") == "None", "svc-headless: clusterIP None")

print("== bundled-in-image opt-out ==")
bundled = render_ok(
    "bundled",
    sets=["runtimeLibraries.bundledInImage=true", "runtimeLibraries.sdkHostPath="],
)
vols = {v["name"] for v in pod_spec(bundled).get("volumes", [])}
check("sdk-lib" not in vols, "bundled: no SDK host mount when image bundles libs")
check(env_value(bundled, "LD_LIBRARY_PATH") is None, "bundled: no LD_LIBRARY_PATH override")

print("== bundledInImage string boolean is normalized (fail closed) ==")
# A quoted/string "false" must NOT be treated as truthy: with an empty SDK path
# the render must fail closed exactly like boolean false.
p = render("strfalse", sets=["runtimeLibraries.sdkHostPath="],
           string_sets=["runtimeLibraries.bundledInImage=false"])
check(p.returncode != 0, "string bundledInImage=false + empty sdkHostPath must fail closed")
# A quoted/string "true" opts out like boolean true.
strtrue = render_ok("strtrue", sets=["runtimeLibraries.sdkHostPath="],
                    string_sets=["runtimeLibraries.bundledInImage=true"])
check("sdk-lib" not in {v["name"] for v in pod_spec(strtrue).get("volumes", [])},
      "string bundledInImage=true skips SDK host mount")

print("== scheduling is overridable ==")
noaff = render_ok("noaff", sets=["sailNodeAffinity=null"])
check("affinity" not in pod_spec(noaff), "noaff: affinity can be disabled via values")
sel = render_ok("sel", sets=["nodeSelector.foo=bar"])
check(
    pod_spec(sel).get("nodeSelector", {}).get("foo") == "bar",
    "sel: extra nodeSelector merged",
)
assert_sail_scheduling(sel, "sel")

print("== exporter.resourceName override flows into the env ==")
rn = render_ok("resname", sets=["exporter.resourceName=example.com/ppu"])
check(
    env_value(rn, "EXPORTER_RESOURCE_NAME") == "example.com/ppu",
    "resname: EXPORTER_RESOURCE_NAME honors the override",
)

print("== standalone manifests parse and match the invariants ==")
with open(f"{INSTALL}/rbac.yaml") as f:
    rbac = [d for d in yaml.safe_load_all(f) if d]
with open(f"{INSTALL}/device-exporter-for-sail-ds.yaml") as f:
    ds_docs = [d for d in yaml.safe_load_all(f) if d]
sa_name = one(rbac, "ServiceAccount")["metadata"]["name"]
crb = one(rbac, "ClusterRoleBinding")
check(
    crb["subjects"][0]["name"] == sa_name and sa_name != "default",
    "standalone: binding targets the dedicated SA, never 'default'",
)
check(not kinds(ds_docs, "Service"), "standalone: no load-balanced Service shipped")
spec = pod_spec(ds_docs)
check(
    spec.get("nodeSelector", {}).get("t-head.cn/ppu.schedule") == "true",
    "standalone: SAIL nodeSelector present",
)
check(
    all(t.get("key") for t in spec.get("tolerations", [])),
    "standalone: tolerations scoped to taint keys",
)
c = container(ds_docs)
ld = next((e.get("value") for e in c.get("env", []) if e["name"] == "LD_LIBRARY_PATH"), None)
vols = {v["name"]: v for v in spec.get("volumes", [])}
check(ld is not None and "ppu-sdk-lib" in vols, "standalone: SDK mount + LD_LIBRARY_PATH present")
check(
    c.get("securityContext", {}).get("readOnlyRootFilesystem") is True,
    "standalone: readOnlyRootFilesystem",
)

print("== run.sh forwards container args ==")
with open(RUN_SH) as f:
    lines = f.read().splitlines()
check(
    'exec /usr/bin/device-exporter-for-sail "$@"' in lines,
    'run.sh: exec forwards "$@" to the exporter',
)

print("== stack placement guards ==")
assert_sail_scheduling(render_ok("stackdefault"), "stackdefault")
_g = ["global.nodeAffinity.matchExpressions[0].key=stack-tier",
      "global.nodeAffinity.matchExpressions[0].operator=In",
      "global.nodeAffinity.matchExpressions[0].values[0]=ai"]
docs = render_ok("stackglobal", sets=["global.nodeSelector.stack-tier=ai"] + _g)
spec = pod_spec(docs)
check(spec.get("nodeSelector", {}).get("stack-tier") == "ai",
      "stackglobal: global nodeSelector merged")
_keys = {e["key"] for t in spec.get("affinity", {}).get("nodeAffinity", {})
         .get("requiredDuringSchedulingIgnoredDuringExecution", {})
         .get("nodeSelectorTerms", []) for e in t.get("matchExpressions", [])}
check("stack-tier" in _keys and "t-head.cn/ppu.schedule" in _keys,
      "stackglobal: global exprs AND-ed with builtin SAIL terms")
docs = render_ok("stackoptout", sets=["ignoreGlobalNodePlacement=true",
                                      "global.nodeSelector.stack-tier=ai"])
check("stack-tier" not in pod_spec(docs).get("nodeSelector", {}),
      "stackoptout: globals ignored")
docs = render_ok("stackstrfalse", string_sets=["ignoreGlobalNodePlacement=false"],
                 sets=["global.nodeSelector.stack-tier=ai"])
check(pod_spec(docs).get("nodeSelector", {}).get("stack-tier") == "ai",
      "stackstrfalse: string false still applies globals")
docs = render_ok("stackclobber", sets=_g + [
    "sailNodeAffinity.preferredDuringSchedulingIgnoredDuringExecution[0].weight=1",
    "sailNodeAffinity.preferredDuringSchedulingIgnoredDuringExecution[0].preference.matchExpressions[0].key=k",
    "sailNodeAffinity.preferredDuringSchedulingIgnoredDuringExecution[0].preference.matchExpressions[0].operator=Exists"])
_na = pod_spec(docs).get("affinity", {}).get("nodeAffinity", {})
check(bool(_na.get("preferredDuringSchedulingIgnoredDuringExecution")),
      "stackclobber: local preferred affinity preserved when globals add required terms")

print()
if FAILURES:
    print(f"{len(FAILURES)} assertion(s) FAILED:")
    for m in FAILURES:
        print("  - " + m)
    sys.exit(1)
print("All structural render assertions passed.")
