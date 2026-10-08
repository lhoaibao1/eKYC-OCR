package server

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

type memberProfile struct {
	Phone             string `json:"phone"`
	IDNumber          string `json:"id_number"`
	DateOfBirth       string `json:"date_of_birth"`
	IDIssueDate       string `json:"id_issue_date"`
	IDIssuePlace      string `json:"id_issue_place"`
	Address           string `json:"address"`
	TaxCode           string `json:"tax_code"`
	BankName          string `json:"bank_name"`
	BankAccountNumber string `json:"bank_account_number"`
	BankAccountName   string `json:"bank_account_name"`
}

var (
	cccdPattern  = regexp.MustCompile(`^[0-9]{9}$|^[0-9]{12}$`)
	phonePattern = regexp.MustCompile(`^[0-9]{9,11}$`)
	taxPattern   = regexp.MustCompile(`^[0-9]{10}$|^[0-9]{12}$|^[0-9]{13}$`) // 12 = CCCD, the personal tax code since 1 Jul 2025
)

func (p *memberProfile) normalize() {
	p.Phone = strings.TrimSpace(p.Phone)
	p.IDNumber = strings.TrimSpace(p.IDNumber)
	p.DateOfBirth = strings.TrimSpace(p.DateOfBirth)
	p.IDIssueDate = strings.TrimSpace(p.IDIssueDate)
	p.IDIssuePlace = strings.TrimSpace(p.IDIssuePlace)
	p.Address = strings.TrimSpace(p.Address)
	p.TaxCode = strings.ReplaceAll(strings.TrimSpace(p.TaxCode), "-", "")
	p.BankName = strings.TrimSpace(p.BankName)
	p.BankAccountNumber = strings.TrimSpace(p.BankAccountNumber)
	p.BankAccountName = strings.TrimSpace(p.BankAccountName)
}

// invalid checks the format of whatever was filled in. Nothing is required here: identity comes from eKYC and
// bank / tax from the member afterwards, so an admin can save a member with only part of it.
func (p memberProfile) invalid() string {
	if p.Phone != "" {
		phone := strings.TrimPrefix(strings.ReplaceAll(p.Phone, " ", ""), "+84")
		phone = strings.TrimPrefix(phone, "0")
		if !phonePattern.MatchString(phone) {
			return "số điện thoại không hợp lệ"
		}
	}
	if p.IDNumber != "" && !cccdPattern.MatchString(p.IDNumber) {
		return "CCCD phải là 12 số, hoặc CMND 9 số"
	}
	if p.DateOfBirth != "" {
		if _, err := time.Parse("2006-01-02", p.DateOfBirth); err != nil {
			return "ngày sinh không hợp lệ"
		}
	}
	if p.IDIssueDate != "" {
		if _, err := time.Parse("2006-01-02", p.IDIssueDate); err != nil {
			return "ngày cấp không hợp lệ"
		}
	}
	if p.TaxCode != "" && !taxPattern.MatchString(p.TaxCode) {
		return "mã số thuế phải là 10, 12 (số CCCD) hoặc 13 số"
	}
	return ""
}

func (s *Server) saveMemberProfile(ctx context.Context, id uuid.UUID, p memberProfile) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO member_profiles (
    publisher_id, phone, id_number, date_of_birth, id_issue_date, id_issue_place,
    address, tax_code, bank_name, bank_account_number, bank_account_name, updated_at
) VALUES (
    $1, $2, $3, NULLIF($4, '')::date, NULLIF($5, '')::date, $6, $7, $8, $9, $10, $11, now()
)
ON CONFLICT (publisher_id) DO UPDATE SET
    phone = EXCLUDED.phone,
    id_number = EXCLUDED.id_number,
    date_of_birth = EXCLUDED.date_of_birth,
    id_issue_date = EXCLUDED.id_issue_date,
    id_issue_place = EXCLUDED.id_issue_place,
    address = EXCLUDED.address,
    tax_code = EXCLUDED.tax_code,
    bank_name = EXCLUDED.bank_name,
    bank_account_number = EXCLUDED.bank_account_number,
    bank_account_name = EXCLUDED.bank_account_name,
    updated_at = now()`,
		id, p.Phone, p.IDNumber, p.DateOfBirth, p.IDIssueDate, p.IDIssuePlace,
		p.Address, p.TaxCode, p.BankName, p.BankAccountNumber, p.BankAccountName)
	return err
}

func (s *Server) memberProfiles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]memberProfile, error) {
	out := map[uuid.UUID]memberProfile{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT publisher_id, phone, id_number,
       COALESCE(to_char(date_of_birth, 'YYYY-MM-DD'), ''),
       COALESCE(to_char(id_issue_date, 'YYYY-MM-DD'), ''),
       id_issue_place, address, tax_code, bank_name, bank_account_number, bank_account_name
FROM member_profiles WHERE publisher_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var p memberProfile
		if err := rows.Scan(&id, &p.Phone, &p.IDNumber, &p.DateOfBirth, &p.IDIssueDate, &p.IDIssuePlace, &p.Address, &p.TaxCode, &p.BankName, &p.BankAccountNumber, &p.BankAccountName); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

func applyProfile(dst map[string]any, p memberProfile) {
	dst["phone"] = p.Phone
	dst["id_number"] = p.IDNumber
	dst["date_of_birth"] = p.DateOfBirth
	dst["id_issue_date"] = p.IDIssueDate
	dst["id_issue_place"] = p.IDIssuePlace
	dst["address"] = p.Address
	dst["tax_code"] = p.TaxCode
	dst["bank_name"] = p.BankName
	dst["bank_account_number"] = p.BankAccountNumber
	dst["bank_account_name"] = p.BankAccountName
}

func blankProfile() memberProfile { return memberProfile{} }
