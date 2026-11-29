# Owned module distribution

The accepted identity is `go.izoone.com/robotgo`, with the existing root layout
and v1 API. The next proposed version is `v1.0.4`; the source version is not a
publication receipt. Historical GitHub module versions, tags, release assets
and dated evidence remain immutable. Historical v2 beta tags do not select a
new `/v2` module or justify moving existing refs. Consumers must change all
owned imports together, including subpackages; mixing old and new paths gives
distinct Go types.

The API compatibility files receive the owned module-prefix substitution and
one explicit `Version` release-metadata value update.
All 14 variants, declarations, JSON fields, signatures and third-party package
identities retain their contracts. The current imgo `v0.44.0` dependency and
LAB-423 image compatibility wrappers/tests stay unchanged.

## Build artifact contract

`internal/cmd/modulezip` prepares three standard library artifacts from an
unprefixed committed Git ZIP. It neither publishes nor qualifies a release.
Use the toolchain declared in the source's `go.mod` and a clean exact-source checkout. An authorized caller must bind
the reviewed source commit/tree, immutable tag and commit timestamp before
packaging; the command verifies the declared module and source `Version`.
It uses `golang.org/x/mod/zip` for creation and validation, retains original
`go.mod` bytes, refuses an existing output directory and removes partial output.

```sh
commit=$(git rev-parse HEAD)
commit_time=$(git show -s --format=%cI "$commit")
git archive --format=zip "$commit" > "$TMPDIR/robotgo-source.zip"
CGO_ENABLED=0 go run ./internal/cmd/modulezip \
  -version v1.0.4 -time "$commit_time" -out "$TMPDIR/robotgo-module" \
  < "$TMPDIR/robotgo-source.zip"
```

| Artifact | Immutable content |
| --- | --- |
| `go-module.info` | `Version` and exact source commit `Time` in UTC RFC3339 |
| `go-module.mod` | Original committed root `go.mod` |
| `go-module.zip` | Standard ZIP rooted at `go.izoone.com/robotgo@v1.0.4/` |

The protected host publisher must independently verify source/tree/time,
version, standard ZIP rules, exact archive members, original manifest bytes
and checksums against the committed source. The helper alone does not prove
source provenance, retained platform qualification or safe public visibility.

## Native integration boundary

Prepare and approve the exact release candidate from canonical Entire
`main`. Require its successful native CI and the full GitHub Release Evidence
bundle on its immutable `ci/entire/<sha>` ref. Retain the 29 check names and six
platform snapshots. Use the native release graph and approved-tag handoff
after the controller, worker definitions and static routes are admitted.

The isolated child checks out the annotated tag, builds the module and copies
five named files into its private artifact directory. The fixed host controller
checks the approved source and exact tagged build bytes before publishing them
under its immutable version root. It verifies the public manifest, Go proxy
checksums and version catalog before writing native source evidence. Existing
GitHub release tags and assets retain their original publication path.

The operator approval is a root-owned, protected `vX.Y.Z.json` in
`/etc/entire-dagu/robotgo-release-approvals`. The controller reads the matching
`vX.Y.Z.evidence.tar.gz` there. The approval's `source` object binds `tag`,
`tag_object`, `commit`, `tree`, `commit_time` and `go_version`. The `github`
object binds `run_id`, `attempt` and `bundle_sha256`. Record the successful
`ovh_run_id` and SHA-256 for `go-module.info`, `go-module.mod`, `go-module.zip`
and `release-notes.md` in `files`. Set `schema_version` to `1`. Verify the exact
successful hosted run and independently rebuild the module from the candidate
before approving those bytes. Install the canonical check manifest alongside
the reviewed controller.

The approved public protocol is HTTPS vanity discovery with `vcs=mod` and
static Go proxy `@v/list`, version `.info`, `.mod` and `.zip` responses. The
public route serves only approved immutable artifacts and a derived version
catalog; Git objects, credentials, worker state and captures stay private.
Missing versions must fail, writes must be refused, and conflicting retries
must fail without replacing any published byte. A byte-identical retry may
repair only derived catalogs.

## Consumer acceptance

After authorized publication, use an empty credential-free client and default
`GOPROXY=https://proxy.golang.org,direct` and `GOSUMDB=sum.golang.org`, then
repeat with direct vanity discovery. Keep normal checksum verification enabled.
Download `go.izoone.com/robotgo@v1.0.4`, inspect module sums/build information,
and compile a fresh library consumer importing the root, `agent`, `base` and
`input/portal` with `CGO_ENABLED=0`; reference exported types without executing
desktop/input APIs. Also validate the native consumer on qualified native
workers. Prove no first-party GitHub fallback or hidden credentials, reject
missing/corrupt/conflicting inputs and verify immutable retries. A local ZIP
check is only packaging evidence, not public proxy/checksum acceptance.

Synthetic protocol fixtures must use `example.invalid` with any checksum
exception scoped to that fixture. Never submit synthetic production-path bytes
to the public checksum service. Third-party dependencies and the public Go
proxy/checksum services retain their own network and residency boundaries.
