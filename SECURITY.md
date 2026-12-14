# Security policy

## Reporting a vulnerability

Please **do not** open a public issue for security problems. Use GitHub's
[private vulnerability reporting](../../security/advisories/new) instead, and include
the steps to reproduce and the affected version. You should get a reply within a week.

## How the app handles credentials

- Credentials are kept in the local config file only. They are never sent anywhere
  except to the endpoint configured for that connection.
- Stored secrets never travel back to the UI layer: the connection editor shows an
  empty secret field ("leave empty to keep"), and duplicating or testing a connection
  reuses the stored secret inside the backend.
- The config file is created and rewritten with mode `0600`, through a temporary file
  that replaces it atomically. The app does not encrypt the file; protect it like any
  other secret and use narrowly scoped keys.
- Downloads are confined to the folder you choose: object keys containing `..` or
  absolute paths are rejected.
- Previews never execute content: images (including SVG) are shown through `<img>`,
  and text is rendered as text.
- Pre-signed links grant access to one object to anyone holding the link until it
  expires (at most 7 days).
