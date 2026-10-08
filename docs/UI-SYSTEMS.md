# UI systems

Five names exist: Astra, Bento, Executive, Charm, Perspective. They are selected in Appearance and stored on the server.

What is actually different today:

- `HubCompose` changes the DOM of the dashboard and the campaign detail (stack, two-column, metric bar, rounded stack, narrow editorial column).
- `RecordPage` changes the header and the order of catalog versus table for list pages that use it, including campaigns, leads, finance lists, UPL, TKTT and lost orders.
- `HubFrame` is one shell for every theme: `.nova-shell`, `.nova-sidebar`, `.app-topbar`. This is intentional after the shell disappeared when an alternate frame was not registered.

What is not done:

- Navigation, settings, appearance and update do not each have five compositions.
- Light and dark are stored (`color_mode`) but not audited on every component.
- A theme must not be described as a full product skin until those screens differ in structure and a browser has rendered them.

Assets: do not stack a second logo on the framework mark. Use the appearance logo slots (`logo_url`, sidebar logo) already returned by the appearance API.
