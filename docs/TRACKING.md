# Tracking and click ids

A tracking link is owned by one tenant, project, campaign, and publisher. The short code is 16 random hex characters from 8 bytes. It is not an employee code.

`GET /api/v1/track/{code}`:

1. Loads the link by code. Inactive links and inactive campaigns return 404.
2. Requires the tenant license to allow the `tracking` module.
3. Creates a click row and redirects to the destination with `{click_id}` and the other macros expanded.

The click row stores the link, publisher, campaign, project, tenant, time, IP, user agent, referer, destination, sub ids, and UTM values. There is no update statement for clicks. They are immutable.

## Click id

`clk_` plus 32 hex characters (128 random bits).

- Unique via the `clicks.public_id` unique index.
- Not sequential, so a public id cannot be guessed by incrementing.
- Safe to put on a redirect URL and on a later postback.
- The internal UUID stays in the database. Callers only see `public_id`.
- The server assigns it. A client-supplied click id is never inserted as the identity of a new click. A postback may quote an existing public id so the conversion can be attributed.

Sub ids on the query string override the values stored on the link. UTM values come from the link.
