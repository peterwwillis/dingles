# Release Process

This document describes how to create a new release of dingles.

## Prerequisites

1. WoodpeckerCI must be enabled for this repository
2. The following secrets must be configured in WoodpeckerCI:
   - `codeberg_token`: A Codeberg personal access token with `write:repository` and `read:misc` scopes
3. The repository must be set to "Trusted" in WoodpeckerCI settings (for Docker buildx)
4. "Require approval for" should be set appropriately (e.g., "Forked repositories" or "All pipelines")

## Release Workflow

### Automatic Version Detection

The release workflow automatically determines the next version based on conventional commits:

- `feat:` commits → minor version bump (e.g., v1.2.0 → v1.3.0)
- `fix:` commits → patch version bump (e.g., v1.2.0 → v1.2.1)
- `BREAKING CHANGE:` or `feat!:` → major version bump (e.g., v1.2.0 → v2.0.0)

### Creating a Release

1. **Ensure all changes are committed and pushed to the main branch**

2. **Navigate to WoodpeckerCI**
   - Go to your WoodpeckerCI instance
   - Select the dingles repository
   - Click "New Pipeline"

3. **Select the release-create workflow**
   - Choose the `release-create` pipeline
   - Click "Start Pipeline"

4. **The workflow will:**
   - Run lint checks (`go vet`)
   - Run unit and integration tests
   - Run end-to-end tests
   - Build binaries for all platforms:
     - Linux: amd64, arm64
     - macOS: amd64, arm64
     - Windows: amd64, arm64
   - Generate changelog from conventional commits
   - Build and push Docker image to Codeberg registry
   - Create a git tag for the new version
   - Create a Codeberg release with all binary artifacts

5. **Verify the release**
   - Check the Codeberg repository for the new tag
   - Verify the release page has all artifacts
   - Verify the Docker image is available in the Codeberg container registry

## Build Artifacts

Each release produces the following artifacts:

| Platform | Architecture | File |
|----------|--------------|------|
| Linux | amd64 | `dingles-linux-amd64.tar.gz` |
| Linux | arm64 | `dingles-linux-arm64.tar.gz` |
| macOS | amd64 | `dingles-darwin-amd64.tar.gz` |
| macOS | arm64 | `dingles-darwin-arm64.tar.gz` |
| Windows | amd64 | `dingles-windows-amd64.zip` |
| Windows | arm64 | `dingles-windows-arm64.zip` |

## Docker Image

The Docker image is pushed to:
```
codeberg.org/mutablecc/dingles:latest
codeberg.org/mutablecc/dingles:v1.2.3
```

## Troubleshooting

### Pipeline fails with "untrusted" error
- Enable "Trusted" mode in WoodpeckerCI repository settings

### Docker build fails
- Ensure Docker buildx is available on the WoodpeckerCI agent
- Check that the agent has privileged mode enabled

### Release upload fails
- Verify the `codeberg_token` secret has the correct scopes
- Check that the Codeberg API is accessible from the WoodpeckerCI agent

### Version not detected correctly
- Ensure commits follow conventional commit format: `feat:`, `fix:`, `docs:`, etc.
- Check the changelog output in the pipeline logs

## Local Testing

You can test the changelog generation locally:

```bash
./scripts/generate-changelog.sh
cat dist/CHANGELOG.md
cat dist/VERSION
```

## Using the Release Skill

If you are using [OpenCode](https://opencode.ai), the `release` skill automates this workflow. Load it with:

```
/release
```

Or ask OpenCode to "issue a new release" and it will load the skill automatically.
