CREATE TABLE IF NOT EXISTS member_profiles (
    publisher_id uuid PRIMARY KEY REFERENCES publishers (id) ON DELETE CASCADE,
    phone text NOT NULL DEFAULT '',
    id_number text NOT NULL DEFAULT '',
    date_of_birth date,
    id_issue_date date,
    id_issue_place text NOT NULL DEFAULT '',
    address text NOT NULL DEFAULT '',
    tax_code text NOT NULL DEFAULT '',
    bank_name text NOT NULL DEFAULT '',
    bank_account_number text NOT NULL DEFAULT '',
    bank_account_name text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
