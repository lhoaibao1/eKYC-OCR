CREATE TABLE install_appearance (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    ui_system text NOT NULL DEFAULT 'astra' CHECK (ui_system IN ('astra', 'bento', 'executive', 'charm', 'perspective')),
    color_mode text NOT NULL DEFAULT 'dark' CHECK (color_mode IN ('light', 'dark')),
    product_name text NOT NULL DEFAULT '3RDVN HUB',
    browser_title text NOT NULL DEFAULT '3RDVN HUB',
    tagline text NOT NULL DEFAULT '',
    sidebar_title text NOT NULL DEFAULT '3RDVN HUB',
    logo_url text NOT NULL DEFAULT '',
    favicon_url text NOT NULL DEFAULT '',
    topbar_logo_url text NOT NULL DEFAULT '',
    sidebar_logo_url text NOT NULL DEFAULT '',
    accent text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO install_appearance (id) VALUES (true);
