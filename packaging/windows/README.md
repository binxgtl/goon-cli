# Windows launcher resources

The x64 Go launcher embeds the same terminal mark as the app. Explorer receives
a multi-size icon, product/version metadata and an as-invoker manifest. The
precompiled `desktop/resource_windows_amd64.syso` is a resource-only AMD64
COFF object, so ordinary Go builds need no resource compiler or icon tooling.
There is no machine code in this object.

To update the icon after changing `desktop/web/mark.svg`, use Inkscape and
Python with Pillow (development tools only):

```sh
python3 packaging/windows/make-icon.py
```

When changing the Studio version, update `studio.rc` and `studio.manifest` to
match the desktop version. Rebuild the object with GNU MinGW binutils from
the checkout root; no downloads or elevated privileges are needed:

```sh
(cd packaging/windows && x86_64-w64-mingw32-windres \
   --target=pe-x86-64 --input-format=rc --output-format=coff \
   -i studio.rc -o ../../desktop/resource_windows_amd64.syso)
x86_64-w64-mingw32-objdump -h desktop/resource_windows_amd64.syso
```

The section table should contain only `.rsrc`. The manifest does not request
administrator access. Generated Windows binaries are unsigned unless a
publisher signs them independently.
