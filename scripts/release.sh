#!/usr/bin/env bash
# Local release runner: the laptop-side equivalent of the Woodpecker
# release-create pipeline. Verifies the tree, runs the test suite, derives
# the next version from conventional commits (or accepts an override),
# folds the release notes into CHANGELOG.md, cross-compiles all release
# artifacts, tags, and (optionally) pushes and publishes the Codeberg
# release via API.
#
# Usage: scripts/release.sh [--version vX.Y.Z] [--skip-tests] [--push]
#                           [--release] [--docker] [--dry-run] [-h]
#
#   --version vX.Y.Z  Override the auto-detected next version. Required
#                     when commits since the last tag carry no conventional
#                     feat:/fix:/BREAKING markers (bump would be "none").
#   --skip-tests      Skip the test suite (use for re-runs after a green
#                     `make build`; never for a real release).
#   --push            Push main and the tag to origin after tagging.
#   --release         Publish a Codeberg release with the built artifacts
#                     (implies --push; uses CODEBERG_TOKEN from the env,
#                     or loads it from 1Password via the op CLI).
#   --docker          Also build and push the multi-arch Docker image.
#   --dry-run         Print what would happen; run nothing destructive.

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

VERSION=""
SKIP_TESTS=0
DO_PUSH=0
DO_RELEASE=0
DO_DOCKER=0
DRY_RUN=0

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mWARN\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31mERROR\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
    case "$1" in
        --version) VERSION="${2:?missing argument for --version}"; shift 2 ;;
        --skip-tests) SKIP_TESTS=1; shift ;;
        --push) DO_PUSH=1; shift ;;
        --release) DO_RELEASE=1; DO_PUSH=1; shift ;;
        --docker) DO_DOCKER=1; shift ;;
        --dry-run) DRY_RUN=1; shift ;;
        -h|--help) sed -n '2,17p' "$0"; exit 0 ;;
        *) die "unknown option: $1 (see --help)" ;;
    esac
done

maybe() {
    # maybe <description> <cmd...>: run the command unless --dry-run.
    if [ "$DRY_RUN" = "1" ]; then
        log "[dry-run] $*"
    else
        "$@"
    fi
}

# ---------------------------------------------------------------- pre-checks
log "Pre-checks"

# Fail fast on missing tools before anything is modified. Each check is
# gated on the step that actually needs it, so --dry-run stays side-effect
# free and unrelated options never demand unrelated tools. This catches
# e.g. a shell whose PATH lacks Go before the changelog has been folded
# and the tree left dirty.
need() {
    # need <cmd> [hint]
    command -v "$1" >/dev/null 2>&1 && return 0
    die "required tool '$1' not found in PATH${2:+; hint: $2}"
}

if [ "$DRY_RUN" = "0" ]; then
    if ! command -v go >/dev/null 2>&1; then
        # Go is often installed outside the shell's PATH (e.g. ~/.local/go).
        # Discover it in common locations and prepend it so the script runs
        # from any shell without PATH gymnastics on the command line.
        GO_BIN=""
        for candidate in /usr/local/go/bin "$HOME"/.local/go/*/bin /opt/go/bin /usr/lib/go/bin; do
            if [ -x "$candidate/go" ]; then GO_BIN="$candidate"; fi
        done
        if [ -n "$GO_BIN" ]; then
            export PATH="$GO_BIN:$PATH"
            log "Go not on PATH; using $GO_BIN"
        fi
    fi
    need go "no Go toolchain found in PATH or in the usual install locations (~/.local/go/*, /usr/local/go, /opt/go); install Go or prepend its bin dir to PATH"
    go version >/dev/null 2>&1 || die "'go' found but not runnable; check the Go install"
    if [ "$SKIP_TESTS" = "0" ]; then need make "required to run the test suite"; fi
    need python3 "required for changelog folding and the release API call"
    need tar "required to package the release archives"
    need zip "required to package the Windows archives"
    if [ "$DO_DOCKER" = "1" ]; then
        need docker "required by --docker"
        docker buildx version >/dev/null 2>&1 || die "docker buildx plugin not available (required by --docker)"
    fi
    if [ "$DO_RELEASE" = "1" ]; then
        need curl "required by --release to call the Codeberg API"
        if [ -z "${CODEBERG_TOKEN:-}" ]; then
            # No token in the environment: try to load it from 1Password.
            # The first item whose title starts with "codeberg api token"
            # wins; override with CODEBERG_TOKEN_OP_ITEM=<id-or-title>.
            if command -v op >/dev/null 2>&1; then
                ITEM="${CODEBERG_TOKEN_OP_ITEM:-}"
                if [ -z "$ITEM" ]; then
                    ITEM=$(op item list --format json 2>/dev/null | python3 -c 'import json,sys
items = json.load(sys.stdin)
matches = [i["id"] for i in items if i.get("title", "").lower().startswith("codeberg api token")]
print(matches[0] if matches else "")' 2>/dev/null || true)
                fi
                if [ -n "$ITEM" ]; then
                    CODEBERG_TOKEN=$(op item get "$ITEM" --fields label=credential --reveal 2>/dev/null || true)
                    if [ -n "$CODEBERG_TOKEN" ]; then
                        export CODEBERG_TOKEN
                        log "Loaded CODEBERG_TOKEN from 1Password item '$ITEM'"
                    fi
                fi
            fi
        fi
        [ -n "${CODEBERG_TOKEN:-}" ] || die "CODEBERG_TOKEN is not set and could not be loaded from 1Password (op). Export it manually: CODEBERG_TOKEN=<token> $0 ..."
        # Validate the token against the repo's API before spending minutes
        # building: a rejection here means the token is wrong or expired.
        OWNER=$(git remote get-url origin | sed -E 's#.*[:/]([^/]+)/[^/]+(\.git)?$#\1#')
        REPO=$(git remote get-url origin | sed -E 's#.*[:/][^/]+/([^/.]+)(\.git)?$#\1#')
        if ! curl -sf -o /dev/null -H "Authorization: token $CODEBERG_TOKEN" "https://codeberg.org/api/v1/repos/$OWNER/$REPO"; then
            die "CODEBERG_TOKEN was rejected by the Codeberg API for $OWNER/$REPO (wrong or expired token, or no access to this repo)"
        fi
        log "CODEBERG_TOKEN validated against $OWNER/$REPO"
    fi
    [ -x scripts/generate-changelog.sh ] || die "scripts/generate-changelog.sh is missing or not executable"
fi

DIRTY=$(git status --porcelain --untracked-files=no -- . ':!.pi')
[ -z "$DIRTY" ] || die "working tree has uncommitted changes; commit or stash first"
BRANCH=$(git rev-parse --abbrev-ref HEAD)
[ "$BRANCH" = "main" ] || die "must release from main (currently on $BRANCH)"

git fetch origin main --quiet
BEHIND=$(git rev-list --count HEAD..origin/main)
[ "$BEHIND" = "0" ] || die "main is $BEHIND commit(s) behind origin/main; pull first"

if [ -z "$VERSION" ]; then
    log "Deriving next version from commits since the last tag"
    OUT=$(mktemp)
    ./scripts/generate-changelog.sh >"$OUT" 2>/dev/null || true
    VERSION=$(tail -1 "$OUT")
    rm -f "$OUT"
    case "$VERSION" in
        v*) ;;
        *) die "could not derive next version (got '$VERSION'). Pass --version v2.0.0 explicitly, or write conventional commit subjects (feat:/fix:/feat!:)." ;;
    esac
fi
case "$VERSION" in v[0-9]*.[0-9]*.[0-9]*) ;; *) die "version must look like vX.Y.Z (got '$VERSION')" ;; esac

git rev-parse -q --verify "refs/tags/$VERSION" >/dev/null && die "tag $VERSION already exists"
if [ -f CHANGELOG.md ] && grep -q "^## $VERSION\$" CHANGELOG.md; then
    die "$VERSION already has a section in CHANGELOG.md; was a release attempt interrupted? Clean it up or pick another version"
fi
log "Release version: $VERSION"

# ------------------------------------------------------------------- testing
if [ "$SKIP_TESTS" = "1" ]; then
    warn "skipping the test suite (--skip-tests)"
else
    log "Running the full test suite (make build: lint + unit + integration + e2e)"
    maybe "make build" make build
fi

# ----------------------------------------------------------------- changelog
if [ "$DRY_RUN" = "1" ]; then
    log "[dry-run] would fold dist/CHANGELOG.md ($VERSION) into CHANGELOG.md"
else
    log "Folding release notes into CHANGELOG.md"
    ./scripts/generate-changelog.sh >/dev/null 2>&1 || die "changelog generation failed"
    [ -f dist/CHANGELOG.md ] || die "dist/CHANGELOG.md not generated"

    if [ ! -f CHANGELOG.md ]; then
        printf '# Changelog\n\n' > CHANGELOG.md
        log "Created CHANGELOG.md"
    fi

    # Insert the generated section after the '# Changelog' header, keeping any
    # hand-maintained '## Unreleased' bullets as the leading Highlights block.
    python3 - "$VERSION" <<'PYEOF'
import re, sys

version = sys.argv[1]
changelog = open("CHANGELOG.md").read()
section = open("dist/CHANGELOG.md").read().strip()

m = re.search(r"^## Unreleased\n(.*?)(?=^## |\Z)", changelog, re.M | re.S)
notes = m.group(1).strip() if m else ""
if notes:
    section = "### Highlights (hand-kept notes)\n\n" + notes + "\n\n" + section

changelog = re.sub(r"^(# Changelog\n)", r"\1\n" + section + "\n\n", changelog, count=1, flags=re.M)
# Reset the hand-kept Unreleased section to empty.
changelog = re.sub(r"^## Unreleased\n.*?(?=^## |\Z)", "## Unreleased\n\n_(nothing yet)_\n\n", changelog, flags=re.M | re.S)
open("CHANGELOG.md", "w").write(changelog)
print(f"Added {version} section to CHANGELOG.md")
PYEOF
fi

# -------------------------------------------------------------------- build
log "Cross-compiling release artifacts into dist/"
for target in \
    linux/amd64 linux/arm64 \
    darwin/amd64 darwin/arm64 \
    windows/amd64 windows/arm64; do
    GOOS=${target%/*}; GOARCH=${target#*/}
    ext=""; [ "$GOOS" = "windows" ] && ext=".exe"
    maybe "go build" env CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH \
        go build -trimpath -ldflags "-X main.version=$VERSION -s -w" \
        -o "dist/dingles-$GOOS-$GOARCH$ext" ./cmd/dingles
done
log "Packaging archives"
for f in dist/dingles-*; do
    case "$f" in
        *.tar.gz|*.zip) continue ;;
    esac
    case "$f" in
        *windows*) (cd dist && maybe "zip" zip "$(basename "$f" .exe).zip" "$(basename "$f")") ;;
        *) (cd dist && maybe "tar" tar czf "$(basename "$f").tar.gz" "$(basename "$f")") ;;
    esac
done
maybe "dingles version" env CGO_ENABLED=0 go build -ldflags "-X main.version=$VERSION" -o dingles ./cmd/dingles

if [ "$DO_DOCKER" = "1" ] && [ "$DRY_RUN" = "0" ]; then
    log "Building and pushing the Docker image"
    docker buildx build --platform linux/amd64,linux/arm64 \
        --build-arg "VERSION=$VERSION" \
        -t "codeberg.org/mutablecc/dingles:$VERSION" \
        -t "codeberg.org/mutablecc/dingles:latest" \
        --push .
elif [ "$DO_DOCKER" = "1" ]; then
    log "[dry-run] docker buildx build --push codeberg.org/mutablecc/dingles:$VERSION"
fi

# -------------------------------------------------------------- commit + tag
log "Committing changelog and tagging $VERSION"
git add CHANGELOG.md dist/CHANGELOG.md dist/VERSION
if ! git diff --cached --quiet; then
    maybe git commit -m "chore: release $VERSION"
fi
maybe git tag -a "$VERSION" -m "Release $VERSION"

# ------------------------------------------------------------------- publish
if [ "$DO_PUSH" = "1" ]; then
    log "Pushing main and $VERSION to origin"
    maybe git push origin main "$VERSION"
fi

if [ "$DO_RELEASE" = "1" ]; then
    : "${CODEBERG_TOKEN:?CODEBERG_TOKEN must be set for --release}"
    OWNER=$(git remote get-url origin | sed -E 's#.*[:/]([^/]+)/[^/]+(\.git)?$#\1#')
    REPO=$(git remote get-url origin | sed -E 's#.*[:/][^/]+/([^/.]+)(\.git)?$#\1#')
    API="https://codeberg.org/api/v1/repos/$OWNER/$REPO"
    log "Creating Codeberg release $VERSION"
    if [ "$DRY_RUN" = "0" ]; then
        RELEASE_ID=$(curl -sf -X POST "$API/releases" \
            -H "Authorization: token $CODEBERG_TOKEN" \
            -H "Content-Type: application/json" \
            -d "$(python3 -c 'import json,sys; print(json.dumps({"tag_name": sys.argv[1], "name": sys.argv[1], "body": open("dist/CHANGELOG.md").read(), "draft": False}))' "$VERSION")" \
            | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
        for f in dist/dingles-*.tar.gz dist/dingles-*.zip; do
            log "Uploading $(basename "$f")"
            curl -sf -X POST "$API/releases/$RELEASE_ID/assets?name=$(basename "$f")" \
                -H "Authorization: token $CODEBERG_TOKEN" \
                -F "attachment=@$f" >/dev/null
        done
        log "Release published: https://codeberg.org/$OWNER/$REPO/releases/tag/$VERSION"
    else
        log "[dry-run] would POST $API/releases and upload dist artifacts"
    fi
fi

log "Done. Artifacts in dist/; binary reports: $(./dingles version)"
[ "$DO_PUSH" = "0" ] && [ "$DO_RELEASE" = "0" ] && \
    warn "nothing pushed. Run scripts/release.sh --push --release (with CODEBERG_TOKEN), or trigger the release-create pipeline manually in Woodpecker."
