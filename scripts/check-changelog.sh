#!/usr/bin/env bash
# Pre-push: require an unreleased changie entry, except on release commits ("Release vX.Y.Z").
case "$(git log -1 --format=%s)" in Release\ v*) exit 0 ;; esac
ls .changes/unreleased/*.yaml >/dev/null 2>&1 || { echo "No changelog entry. Run: changie new"; exit 1; }
