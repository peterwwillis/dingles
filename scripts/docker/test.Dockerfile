# The local gate's test image.
#
# The base image is pinned by digest, not by tag: `golang:1.24-alpine` is a
# moving reference, and a gate whose compiler can change underneath it is not a
# gate. The digest below is the linux/amd64 manifest; on another architecture,
# rebuild with the matching digest for that platform (the digest of
# `golang:1.24-alpine` as reported by `docker inspect --format '{{index .RepoDigests 0}}'`
# on that machine) and update this line deliberately.
#
# The packages are pinned to exact versions too, so a rebuild of the same base
# does not silently pick up a different git or python. When a pin stops existing
# upstream (Alpine keeps only the current version in each branch), bump it here
# and say so in the commit: that is the intended friction.
#
# Installed once, used by every run: the test wrappers no longer `apk add` at
# test time, so a cached image needs no package download (see TESTING.md).
FROM golang:1.24-alpine@sha256:8bee1901f1e530bfb4a7850aa7a479d17ae3a18beb6e09064ed54cfd245b7191

# bash: the release tooling and its tests are bash scripts (the repository's own
# hooks and scripts/publish.sh). Alpine's shell is busybox ash.
RUN apk add --no-cache \
        'bash=5.3.3-r1' \
        'git=2.52.1-r0' \
        'python3=3.12.16-r0' \
        'zip=3.0-r13'
