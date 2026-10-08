# Business flows

These are the flows the screens must follow. A field belongs to one object.

## Member

Publisher / staff: name, username, email, phone, staff code, role, scope, status. Not an advertiser and not a campaign.

## Integration

Advertiser connection: API key, API secret, postback URL or token, field mapping, connection state. Secrets are write-only. The postback token is returned once at campaign creation and is not stored in a readable form.

## Project

A project belongs to an advertiser. A campaign belongs to a project. Do not treat project, advertiser and campaign as the same record.

## Campaign / offer

Name, project, advertiser, status, destination URL, eligibility, commission spec (publisher side and advertiser side), conversion cap, slug. Marketplace screens may filter and sort these fields. Do not invent image, category or tag values when the row does not have them.

## Tracking

A tracking link has a short code, a publisher and a campaign. Clicks are events on that link.

## Lead / order

A conversion row is the order: external order id, status, sale amount, publisher commission, advertiser payout, network revenue, timestamps. Status words (`pending`, `approved`, `paid`, `rejected` and the disbursement variants) are not aliases. Do not collapse them in the UI.

## Commission

On transition to `approved`, `backend/internal/commission` writes `commission_snapshot` and the three amounts. Later edits to the campaign spec do not rewrite history. Fixed amounts are minor units, not percents. Percent and tier use basis points.

## Finance

Ledger and payments read the stored amounts. Do not create production payments to test the UI. Do not change payable eligibility without a verified rule.

## UPL / TKTT / lost order

Manual intake around an existing lead or order: list, create, status. Import, assignment, staff-code scope, attachments and reconciliation are not finished. Lists are still authorized by tenant permission `leads.read`, not by staff ownership.

## Reports

Dashboard and report pages aggregate clicks, conversions and the stored money columns for the selected dates. Empty lists stay empty. Do not substitute fake numbers.
