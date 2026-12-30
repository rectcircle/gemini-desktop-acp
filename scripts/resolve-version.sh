#!/usr/bin/env bash
# Shared version & build metadata resolver based on `git describe --tags --always --dirty`.
# Source this file from packaging scripts, or run it directly to print shell exports.
#
# Optional inputs:
#   VERSION       Override display version (e.g. from CI tag or workflow_dispatch)
#   BUILD_NUMBER  Monotonic build number (e.g. GitHub Actions github.run_number; default: 0)

_resolve_gemini_acp_version() {
  local raw_ver="${VERSION:-}"
  local commit dirty_suffix=""

  commit="$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")"

  if [[ -z "$raw_ver" ]]; then
    local desc
    desc="$(git describe --tags --always --dirty 2>/dev/null || echo "")"
    if [[ -z "$desc" ]]; then
      raw_ver="0.0.0-dev"
    elif [[ "$desc" =~ ^v?[0-9]+\.[0-9]+ ]]; then
      raw_ver="${desc#v}"
    else
      if [[ "$desc" == *-dirty ]]; then
        dirty_suffix="-dirty"
        desc="${desc%-dirty}"
      fi
      raw_ver="0.0.0-dev.g${desc}${dirty_suffix}"
    fi
  else
    raw_ver="${raw_ver#v}"
  fi

  local num_ver="0.0.0"
  if [[ "$raw_ver" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
    num_ver="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}"
  elif [[ "$raw_ver" =~ ^([0-9]+)\.([0-9]+) ]]; then
    num_ver="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.0"
  fi

  local build_num="${BUILD_NUMBER:-0}"
  if [[ ! "$build_num" =~ ^[0-9]+$ ]]; then
    build_num="0"
  fi

  local cf_bundle_ver="$build_num"
  if [[ "$build_num" == "0" ]]; then
    cf_bundle_ver="$num_ver"
  fi

  export APP_VERSION="$raw_ver"
  export NUMERIC_VERSION="$num_ver"
  export BUILD_NUMBER="$build_num"
  export CFBUNDLE_VERSION="$cf_bundle_ver"
  export BUILD_COMMIT="$commit"
  export BUILD_DATE="${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
}

_resolve_gemini_acp_version

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  case "${1:-}" in
    --app-version) echo "$APP_VERSION" ;;
    --numeric-version) echo "$NUMERIC_VERSION" ;;
    --build-number) echo "$BUILD_NUMBER" ;;
    --commit) echo "$BUILD_COMMIT" ;;
    *)
      printf 'APP_VERSION=%s\nNUMERIC_VERSION=%s\nBUILD_NUMBER=%s\nCFBUNDLE_VERSION=%s\nBUILD_COMMIT=%s\nBUILD_DATE=%s\n' \
        "$APP_VERSION" "$NUMERIC_VERSION" "$BUILD_NUMBER" "$CFBUNDLE_VERSION" "$BUILD_COMMIT" "$BUILD_DATE"
      ;;
  esac
fi
