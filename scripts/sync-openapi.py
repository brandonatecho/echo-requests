#!/usr/bin/env python3
"""Refresh echoreq/testdata/echo-openapi-v2.json from Echo's published OpenAPI spec.

Keeps only the operations this module calls (and the schemas they reference), so the
vendored file stays small and a diff shows just what matters to us.

  scripts/sync-openapi.py            fetch the live spec and rewrite the vendored file
  scripts/sync-openapi.py --check    exit 1 if the vendored file differs from the live spec
  scripts/sync-openapi.py --from F   trim a local copy instead of fetching (offline use)
"""
import json, sys, urllib.request, pathlib

URL = "https://api.echohq.com/swagger/v2-json"
OUT = pathlib.Path(__file__).resolve().parent.parent / "echoreq" / "testdata" / "echo-openapi-v2.json"
# (path, method) pairs echoreq calls. Keep in step with echoreq/*.go; the contract test
# fails if one of these is missing from the spec.
USED = [
    ("/api/v2/auth/token", "get"),
    ("/api/v2/auth/me", "get"),
    ("/api/v2/packages/{source}/{name}", "get"),
    ("/api/v2/packages/{source}/{name}/versions", "get"),
    ("/api/v2/requests", "get"),
    ("/api/v2/requests", "post"),
    ("/api/v2/requests/status/{requestId}", "get"),
    ("/api/v2/images/{digest}/sboms", "get"),
    ("/api/v2/images/{digest}/sbom/{sbomDigest}/download", "get"),
]

def refs(node, acc):
    if isinstance(node, dict):
        for k, v in node.items():
            if k == "$ref" and isinstance(v, str) and v.startswith("#/components/schemas/"):
                acc.add(v.rsplit("/", 1)[1])
            else:
                refs(v, acc)
    elif isinstance(node, list):
        for v in node:
            refs(v, acc)

def trim(doc):
    paths, missing = {}, []
    for p, m in USED:
        op = doc.get("paths", {}).get(p, {}).get(m)
        if op is None:
            missing.append(f"{m.upper()} {p}")
            continue
        paths.setdefault(p, {})[m] = op
    schemas, todo, all_schemas = {}, set(), doc.get("components", {}).get("schemas", {})
    refs(paths, todo)
    while todo:
        n = todo.pop()
        if n in schemas or n not in all_schemas:
            continue
        schemas[n] = all_schemas[n]
        refs(all_schemas[n], todo)
    out = {"openapi": doc["openapi"], "info": {"title": doc["info"]["title"], "version": doc["info"]["version"]},
           "paths": paths, "components": {"schemas": schemas}}
    return out, missing

def render(d):
    return json.dumps(d, indent=2, sort_keys=True) + "\n"

def main():
    args = sys.argv[1:]
    if "--from" in args:
        doc = json.load(open(args[args.index("--from") + 1]))
    else:
        with urllib.request.urlopen(URL, timeout=60) as r:  # public, no credentials
            doc = json.load(r)
    out, missing = trim(doc)
    if missing:
        sys.exit("operations missing from the live spec (the API changed): " + ", ".join(missing))
    text = render(out)
    if "--check" in args:
        cur = OUT.read_text() if OUT.exists() else ""
        if cur != text:
            sys.exit(f"{OUT.name} is out of date with {URL}; run scripts/sync-openapi.py")
        print("vendored spec is current")
        return
    OUT.write_text(text)
    print(f"wrote {OUT} ({len(out['paths'])} paths, {len(out['components']['schemas'])} schemas)")

main()
