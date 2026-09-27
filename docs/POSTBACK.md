# Postback

Public endpoints:

- `GET /api/v1/postbacks/{campaign_token}`
- `POST /api/v1/postbacks/{campaign_token}`

The token is a random `pb_` secret. Only its SHA-256 hash is stored. It is returned once when the campaign is created and again when rotated.

## Pipeline

1. Hash the token and load the campaign. Unknown tokens return 401. They are not stored, because the tenant cannot be resolved.
2. Require the tenant license to allow `postback`.
3. Read query parameters and, for POST, a JSON object. Money fields must be integers. Floats are rejected.
4. Normalize through the project adapter.
5. Open a transaction and a savepoint.
6. Apply the conversion rules, including idempotency.
7. If apply fails, roll back to the savepoint so a rejected attempt cannot leave a partial earning.
8. Insert the raw postback event with the result, then commit.
9. Return 200, 400, 409, or 422. Stack traces are not returned.

Every attempt that maps to a campaign is an audit row in `postback_events`, including malformed payloads.

A successful approval also enqueues `publisher_postback` on the outbox when the publisher has a postback URL. The worker delivers that job. The API does not sleep or retry inline.
