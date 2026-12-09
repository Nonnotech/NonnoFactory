# Path traversal in Resolve

`Resolve(root, name)` joins `name` to `root` without checking it, so a
request for `../secret.txt` reads a file outside the root.

Return an error that matches `ErrOutside` (with `errors.Is`) for every name
that is not a plain relative path staying under the root:

- an empty name;
- a name that leaves the root, such as `../x` or `a/../../x`;
- an absolute name, such as `/etc/passwd`;
- a name that contains a backslash, a colon or a NUL byte, on every
  operating system, because they mean different things on different
  systems.

A name that stays under the root after cleaning, such as `css/../index.html`
or `./a.txt`, is allowed and resolves to the cleaned path. Symbolic links are
out of scope.
