# Add DELETE /items/{id}

The API can create, list and read items but not delete them. Add
`DELETE /items/{id}`:

- If the item exists, remove it and answer `204 No Content` with an empty
  body. It no longer appears in `GET /items` and `GET /items/{id}` answers 404.
- If no item has that id, answer `404` with the body `{"error":"not found"}`,
  like `GET /items/{id}` does.
- If the id is not an integer, answer `400` with `{"error":"bad id"}`.
- Ids are never reused: an item created after a delete gets a new id.

The existing endpoints must keep working exactly as they do now.
