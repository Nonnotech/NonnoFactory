# Counter crashes when used from several goroutines

Our HTTP handlers share one `Counter`. Under load the process dies with
`fatal error: concurrent map writes`.

Make `Counter` safe for concurrent use: `Add`, `Get` and `Snapshot` may be
called from any number of goroutines at the same time, and no update may be
lost.

`Snapshot` must return a copy. Changing the returned map must not change the
counter, and later calls to `Add` must not change a snapshot already taken.

Keep the exported API as it is.
