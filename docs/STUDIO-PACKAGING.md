# Build a portable Windows preview

Studio is a separate downloadable application. The existing Rust CLI, npm wrapper,
global install instructions and Termux artifacts remain independent. Nothing in
this recipe creates a GitHub Release or publishes to npm.

## Native Windows x64

Build from the same **clean commit** for both executables. Prerequisites: the
Rust toolchain pinned in `rust-toolchain.toml`, the Windows x64 MSVC target and
Visual Studio C++ Build Tools, a Go SDK matching `desktop/go.mod`, Node 22.16+
for the existing Rust notices generator, Git and Python 3.9+. In PowerShell:

```powershell
.\scripts\build-studio-windows.ps1
```

The script produces a ZIP and its SHA-256 sidecar in `dist/studio/`. It does
not require administrator rights or sign binaries. The package needs neither
Node, Go, Python, Rust nor npm on the **recipient's** PC.

## Pack artifacts built elsewhere

The package tool is stdlib-only Python. It neither downloads nor executes the
supplied binaries. On Linux a Windows Go GUI can be cross-built with:

```sh
( cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
    -trimpath -buildvcs=false -ldflags='-s -w -H=windowsgui' -o ../target/Goon-Studio.exe . )
```

Use a matching Windows x64 CLI built natively, or cross-build it with a working
MinGW x64 C compiler, GNU binutils and the Rust Windows GNU target:

```sh
rustup target add x86_64-pc-windows-gnu
cargo build --locked --release --target x86_64-pc-windows-gnu --bin goon
node scripts/third-party-notices.mjs
python3 scripts/pack-desktop.py pack --studio target/Goon-Studio.exe \
    --cli target/x86_64-pc-windows-gnu/release/goon.exe
```

If `CARGO_TARGET_DIR` is customized, pass actual paths to the build products.
Run `pack` in the source checkout used for the executables. Pass `--go-root`
for a non-default Go SDK, `--revision` when building from a source export,
and `--runtime-notice` for additional licensing requirements from your
toolchain. Verify your build has no unbundled non-system DLL imports. Do not
substitute an upstream release binary for an updated source build.

## Verify

```sh
python3 scripts/pack-desktop.py verify dist/studio/Goon-Studio-<version>-<commit>-windows-x64.zip
python3 -m unittest discover -s tests -p test_pack_desktop.py
```

The ZIP check validates its members, internal file hashes, PE32+ x64 machine
type, GUI/console subsystem distinction, and a reviewed list of direct Windows
DLL imports. The binary may also load Windows components dynamically at
runtime; those are not described by the direct import table. It is **not** a signature,
source-to-binary attestation, or Windows runtime test. The archiver normalizes
entry times, paths and permissions and uses stable ordering. Identical input
bytes with the same Python/zlib produce the same ZIP; compilers, target, SDKs,
and linker versions can change the binaries.

On a Windows PC, compare `Get-FileHash -Algorithm SHA256 <archive.zip>` with
the separately provided digest, extract the entire archive and open
`Goon-Studio.exe`. Check offline workspace summaries, keyboard navigation, narrow layout,
folder selection and clean app exit. In PowerShell in the extracted directory,
check `.\goon.exe --version`, `.\goon.exe --help` and
`.\goon.exe --stub --read-only --no-mcp --no-subagents -p "Hello"`. A stub
answer verifies the bundled CLI without using real provider credentials.
Do not disable Windows security controls to run an unsigned preview.

For a repeatable offline runtime check, run
`python scripts/smoke-studio.py <trusted-extracted-directory>` on Windows
(or a native Linux build with `goon-studio` and `goon` side by side). It
starts the real entry points with disposable config and a Unicode workspace,
checks CLI stub and Studio local results, and closes the app. No browser
window, provider credentials, or external service are used.

Add `--live-fixture` to that command to test the bundled sidecar's scoped
streaming mode using a synthetic provider that listens only on localhost.
The test requires no real credential, cancels one stream at the browser,
quits during a second stream, and checks that temporary profiles are removed
without writing to the ordinary profile. This complements, but does not
replace, trying the Explorer launch and Windows folder picker on Windows.
