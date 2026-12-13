package reviewdomain

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrAmbiguousMerchantMatch = errors.New("reviewdomain: normalized payee matches more than one merchant")
var ErrUnusableMerchantName = errors.New("reviewdomain: merchant name cannot be used")

func IsMerchantLinkProblem(err error) bool {
	return errors.Is(err, ErrAmbiguousMerchantMatch) || errors.Is(err, ErrUnusableMerchantName)
}

type MerchantQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

var payeeInstitutionSuffixes = []string{
	"bank syariah indonesia",
	"bank syariah mandiri",
	"bank central asia",
	"bank rakyat indonesia",
	"bank negara indonesia",
	"bank tabungan negara",
	"bank cimb niaga",
	"bank sinarmas",
	"bank maybank",
	"bank muamalat",
	"bank bukopin",
	"bank permata",
	"bank danamon",
	"bank seabank",
	"bank mandiri",
	"bank panin",
	"bank bjb",
	"bank dki",
	"bank mega",
	"bank jago",
	"bank btpn",
	"bank ocbc",
	"bank bca",
	"bank bri",
	"bank bni",
	"bank btn",
	"bank bsi",
	"bank aceh",
	"bank sumut",
	"bank nagari",
	"bank kalsel",
	"bank kaltim",
	"bank kaltara",
	"bank kalteng",
	"bank kalbar",
	"bank jateng",
	"bank jatim",
	"bank bali",
	"bank ntb",
	"bank ntt",
	"bank lampung",
	"bank riau",
	"bank jambi",
	"bank bengkulu",
	"bank banten",
	"bank sulselbar",
	"bank sulsel",
	"bank sulbar",
	"bank sulutgo",
	"bank sulteng",
	"bank sultra",
	"bank papua",
	"bank maluku utara",
	"bank maluku",
	"cimb niaga",
	"shopeepay",
	"shopee pay",
	"linkaja",
	"motionpay",
	"astrapay",
	"sakuku",
	"jenius",
	"isaku",
	"seabank",
	"mandiri",
	"permata",
	"danamon",
	"sinarmas",
	"maybank",
	"muamalat",
	"bukopin",
	"gopay",
	"go pay",
	"ocbc",
	"panin",
	"cimb",
	"btpn",
	"jago",
	"bjb",
	"bca",
	"bri",
	"bni",
	"btn",
	"bsi",
	"ovo",
	"dana",
}

func NormalizePayeeName(raw string) string {
	name := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	withoutAccount := stripTrailingAccountTail(name)
	if withoutAccount == name {
		return name
	}
	name = withoutAccount
	strippedInstitution := false
	for i := 0; i < 4; i++ {
		next := stripInstitutionSuffix(name)
		if next == name {
			break
		}
		strippedInstitution = true
		name = next
	}
	if strippedInstitution && len(strings.Fields(name)) < 2 {
		return withoutAccount
	}
	return name
}

func stripInstitutionSuffix(name string) string {
	lower := strings.ToLower(name)
	best := ""
	for _, suffix := range payeeInstitutionSuffixes {
		if len(suffix) <= len(best) {
			continue
		}
		if lower == suffix || strings.HasSuffix(lower, " "+suffix) {
			best = suffix
		}
	}
	if best == "" {
		return name
	}
	cut := len([]rune(name)) - len([]rune(best))
	return strings.Join(strings.Fields(strings.TrimSpace(string([]rune(name)[:cut]))), " ")
}

func stripTrailingAccountTail(name string) string {
	fields := strings.Fields(name)
	groups := 0
	for i := len(fields) - 1; i >= 0; i-- {
		if !accountDigitGroup(fields[i]) {
			break
		}
		groups++
	}
	if groups == 0 {
		return name
	}
	if groups == 1 && len(fields[len(fields)-1]) < 6 {
		return name
	}
	if groups >= len(fields) {
		return ""
	}
	return strings.Join(fields[:len(fields)-groups], " ")
}

func accountDigitGroup(value string) bool {
	digits := 0
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}
		if r != '-' && r != '.' && r != '*' {
			return false
		}
	}
	return digits > 0
}

func lowerCollapse(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func ExistingMerchantID(ctx context.Context, q MerchantQuerier, household, raw string) (string, error) {
	exact := lowerCollapse(raw)
	if exact == "" {
		return "", nil
	}
	id, err := matchAliasMerchant(ctx, q, household, []string{exact})
	if err != nil || id != "" {
		return id, err
	}
	normalized := lowerCollapse(NormalizePayeeName(raw))
	if normalized != "" && normalized != exact {
		id, err = matchAliasMerchant(ctx, q, household, []string{normalized})
		if err != nil || id != "" {
			return id, err
		}
	}
	id, err = matchNamedMerchant(ctx, q, household, []string{exact})
	if err != nil || id != "" {
		return id, err
	}
	if normalized == "" || normalized == exact {
		return "", nil
	}
	return matchNamedMerchant(ctx, q, household, []string{normalized})
}

func matchAliasMerchant(ctx context.Context, q MerchantQuerier, household string, names []string) (string, error) {
	var count int
	var id *string
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT ma.normalized_merchant_id),min(ma.normalized_merchant_id::text)
		FROM merchant_alias ma
		JOIN merchant m ON m.id=ma.normalized_merchant_id AND m.household_id=ma.household_id
		WHERE ma.household_id=$1 AND lower(regexp_replace(btrim(ma.raw_name),'[[:space:]]+',' ','g'))=ANY($2::text[])`, household, names).Scan(&count, &id); err != nil {
		return "", err
	}
	if count > 1 {
		return "", ErrAmbiguousMerchantMatch
	}
	if count != 1 || id == nil {
		return "", nil
	}
	return *id, nil
}

func matchNamedMerchant(ctx context.Context, q MerchantQuerier, household string, names []string) (string, error) {
	var count int
	var id *string
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT m.id),min(m.id::text)
		FROM merchant m
		WHERE m.household_id=$1 AND lower(regexp_replace(btrim(m.normalized_name),'[[:space:]]+',' ','g'))=ANY($2::text[])`, household, names).Scan(&count, &id); err != nil {
		return "", err
	}
	if count > 1 {
		return "", ErrAmbiguousMerchantMatch
	}
	if count != 1 || id == nil {
		return "", nil
	}
	return *id, nil
}

func ResolveOrCreateMerchant(ctx context.Context, q MerchantQuerier, household, raw string) (string, error) {
	raw = strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if raw == "" {
		return "", nil
	}
	id, err := ExistingMerchantID(ctx, q, household, raw)
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, nil
	}
	if strings.TrimSpace(NormalizePayeeName(raw)) == "" {
		return "", ErrUnusableMerchantName
	}
	stored := raw
	if runes := []rune(stored); len(runes) > 160 {
		stored = string(runes[:160])
	}
	return InsertMerchantRow(ctx, q, household, stored, merchantUpsertSQL)
}

const merchantUpsertSQL = `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) ON CONFLICT(household_id,(lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g')))) DO UPDATE SET updated_at=merchant.updated_at RETURNING id`

type savepointBeginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

func InsertMerchantRow(ctx context.Context, q MerchantQuerier, household, stored, upsertSQL string) (string, error) {
	if beginner, ok := q.(savepointBeginner); ok {
		sp, err := beginner.Begin(ctx)
		if err != nil {
			return "", err
		}
		id, insertErr := scanMerchantID(ctx, sp, upsertSQL, household, stored)
		if insertErr == nil {
			if err := sp.Commit(ctx); err != nil {
				return "", err
			}
			return id, nil
		}
		_ = sp.Rollback(ctx)
		return merchantAfterConflict(ctx, q, household, stored, insertErr)
	}
	id, err := scanMerchantID(ctx, q, upsertSQL, household, stored)
	if err != nil {
		return merchantAfterConflict(ctx, q, household, stored, err)
	}
	return id, nil
}

func scanMerchantID(ctx context.Context, q MerchantQuerier, upsertSQL, household, stored string) (string, error) {
	var id string
	err := q.QueryRow(ctx, upsertSQL, household, stored).Scan(&id)
	return id, err
}

func merchantAfterConflict(ctx context.Context, q MerchantQuerier, household, stored string, insertErr error) (string, error) {
	var pgErr *pgconn.PgError
	if !errors.As(insertErr, &pgErr) || pgErr.Code != "23505" {
		return "", insertErr
	}
	id, err := ExistingMerchantID(ctx, q, household, stored)
	if err != nil || id == "" {
		return "", insertErr
	}
	return id, nil
}

type AliasQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func ExecAliasUpsert(ctx context.Context, q AliasQuerier, upsert func(AliasQuerier) error, exists func(AliasQuerier) (bool, error)) error {
	if beginner, ok := q.(savepointBeginner); ok {
		sp, err := beginner.Begin(ctx)
		if err != nil {
			return err
		}
		if err := upsert(sp); err == nil {
			return sp.Commit(ctx)
		} else {
			_ = sp.Rollback(ctx)
			return aliasAfterConflict(ctx, q, upsert, exists, err)
		}
	}
	if err := upsert(q); err != nil {
		return aliasAfterConflict(ctx, q, upsert, exists, err)
	}
	return nil
}

func aliasAfterConflict(ctx context.Context, q AliasQuerier, upsert func(AliasQuerier) error, exists func(AliasQuerier) (bool, error), insertErr error) error {
	var pgErr *pgconn.PgError
	if !errors.As(insertErr, &pgErr) || pgErr.Code != "23505" {
		return insertErr
	}
	if pgErr.ConstraintName != "merchant_alias_household_id_raw_name_key" && pgErr.ConstraintName != "merchant_alias_household_normalized_raw_unique" {
		return insertErr
	}
	ok, err := exists(q)
	if err != nil || !ok {
		return insertErr
	}
	if err := upsert(q); err != nil {
		return insertErr
	}
	return nil
}

func CheckMerchantLink(ctx context.Context, q MerchantQuerier, household, raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	id, err := ExistingMerchantID(ctx, q, household, raw)
	if err != nil {
		return err
	}
	if id != "" {
		return nil
	}
	if strings.TrimSpace(NormalizePayeeName(raw)) == "" {
		return ErrUnusableMerchantName
	}
	return nil
}

func MerchantLinkNeedsReview(ctx context.Context, q MerchantQuerier, household, raw string) (bool, error) {
	err := CheckMerchantLink(ctx, q, household, raw)
	if IsMerchantLinkProblem(err) {
		return true, nil
	}
	return false, err
}

type MerchantMemoryMatch struct {
	MerchantID string
	CategoryID string
	Slug       string
}

func LookupMerchantMemory(ctx context.Context, q MerchantQuerier, household, raw string) (*MerchantMemoryMatch, error) {
	exact := lowerCollapse(raw)
	if exact == "" {
		return nil, nil
	}
	match, aliases, err := lookupMerchantMemoryName(ctx, q, household, exact)
	if err != nil || aliases > 0 {
		return match, err
	}
	normalized := lowerCollapse(NormalizePayeeName(raw))
	if normalized == "" || normalized == exact {
		return nil, nil
	}
	match, _, err = lookupMerchantMemoryName(ctx, q, household, normalized)
	return match, err
}

func lookupMerchantMemoryName(ctx context.Context, q MerchantQuerier, household, name string) (*MerchantMemoryMatch, int, error) {
	var aliases, merchants, categories int
	var merchantID, categoryID, slug *string
	if err := q.QueryRow(ctx, `SELECT count(*),
		count(DISTINCT ma.normalized_merchant_id) FILTER (WHERE ma.auto_apply AND ma.created_from_user_confirmation AND c.id IS NOT NULL),
		count(DISTINCT ma.default_category_id) FILTER (WHERE ma.auto_apply AND ma.created_from_user_confirmation AND c.id IS NOT NULL),
		min(ma.normalized_merchant_id::text) FILTER (WHERE ma.auto_apply AND ma.created_from_user_confirmation AND c.id IS NOT NULL),
		min(c.id::text) FILTER (WHERE ma.auto_apply AND ma.created_from_user_confirmation AND c.id IS NOT NULL),
		min(c.slug) FILTER (WHERE ma.auto_apply AND ma.created_from_user_confirmation AND c.id IS NOT NULL)
		FROM merchant_alias ma
		JOIN merchant m ON m.id=ma.normalized_merchant_id AND m.household_id=ma.household_id
		LEFT JOIN category c ON c.id=ma.default_category_id AND c.household_id=ma.household_id AND c.active
		WHERE ma.household_id=$1 AND lower(regexp_replace(btrim(ma.raw_name),'[[:space:]]+',' ','g'))=$2`, household, name).Scan(&aliases, &merchants, &categories, &merchantID, &categoryID, &slug); err != nil {
		return nil, 0, err
	}
	if aliases == 0 || merchants != 1 || categories != 1 || merchantID == nil || categoryID == nil || slug == nil {
		return nil, aliases, nil
	}
	return &MerchantMemoryMatch{MerchantID: *merchantID, CategoryID: *categoryID, Slug: *slug}, aliases, nil
}
