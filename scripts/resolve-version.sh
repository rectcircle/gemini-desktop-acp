#!/usr/bin/env bash
# Shared version & build metadata resolver based on `git describe --tags --always --dirty`.
# Source this file from packaging scripts, or run it directly to print shell exports.
#
# Optional inputs:
#   VERSION            Override display version (e.g. from CI tag or workflow_dispatch)
#   BUILD_NUMBER       Override monotonic build number (default: git rev-list --count HEAD)
#   CF_BUNDLE_VERSION  Override CFBundleVersion directly (takes precedence over BUILD_NUMBER)
#   REPO_DIR           Optional git repository path (default: current directory)

_resolve_gemini_acp_version() {
  local raw_ver="${VERSION:-}"
  local repo_dir="${REPO_DIR:-.}"
  local commit dirty_suffix=""

  commit="$(git -C "$repo_dir" rev-parse --short HEAD 2>/dev/null || echo "unknown")"

  if [[ -z "$raw_ver" ]]; then
    local desc
    desc="$(git -C "$repo_dir" describe --tags --always --dirty 2>/dev/null || echo "")"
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

  local explicit_build=""
  if [[ -n "${CF_BUNDLE_VERSION:-}" && "${CF_BUNDLE_VERSION}" != "0" ]]; then
    explicit_build="${CF_BUNDLE_VERSION}"
  elif [[ -n "${BUILD_NUMBER:-}" && "${BUILD_NUMBER}" != "0" ]]; then
    explicit_build="${BUILD_NUMBER}"
  fi

  local build_num=""
  if [[ -n "$explicit_build" ]]; then
    if [[ ! "$explicit_build" =~ ^[0-9]+(\.[0-9]+)*$ ]]; then
      printf 'Invalid build number: %s\n' "$explicit_build" >&2
      return 1
    fi
    build_num="$explicit_build"
  else
    build_num="$(git -C "$repo_dir" rev-list --count HEAD 2>/dev/null || true)"
    if [[ ! "$build_num" =~ ^[1-9][0-9]*$ ]]; then
      build_num="1"
    fi
  fi

  local cf_bundle_ver="$build_num"

  export APP_VERSION="$raw_ver"
  export NUMERIC_VERSION="$num_ver"
  export BUILD_NUMBER="$build_num"
  export CFBUNDLE_VERSION="$cf_bundle_ver"
  export BUILD_COMMIT="$commit"
  export BUILD_DATE="${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
}

if ! _resolve_gemini_acp_version; then
  if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    exit 1
  fi
  return 1
fi

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  case "${1:-}" in
    --app-version) echo "$APP_VERSION" ;;
    --numeric-version) echo "$NUMERIC_VERSION" ;;
    --build-number) echo "$BUILD_NUMBER" ;;
    --cf-bundle-version) echo "$CFBUNDLE_VERSION" ;;
    --commit) echo "$BUILD_COMMIT" ;;
    *)
      printf 'APP_VERSION=%s\nNUMERIC_VERSION=%s\nBUILD_NUMBER=%s\nCFBUNDLE_VERSION=%s\nBUILD_COMMIT=%s\nBUILD_DATE=%s\n' \
        "$APP_VERSION" "$NUMERIC_VERSION" "$BUILD_NUMBER" "$CFBUNDLE_VERSION" "$BUILD_COMMIT" "$BUILD_DATE"
      ;;
  esac
fi
