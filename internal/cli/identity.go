package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"

	"github.com/abn/relay/internal/declarative"
	"github.com/abn/relay/internal/store"
	"github.com/abn/relay/internal/store/gen"
)

func newDomainClaimCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "domain-claim",
		Short: "Manage organisation domain claims",
	}
	cmd.AddCommand(newDomainClaimAddCommand())
	cmd.AddCommand(newDomainClaimRemoveCommand())
	cmd.AddCommand(newDomainClaimListCommand())
	return cmd
}

func newMemberCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "member",
		Short: "Manage organisation members",
	}
	cmd.AddCommand(newMemberGrantCommand())
	return cmd
}

func resolveIdentityDatabaseURL(flagURL string, embedded bool) (string, error) {
	url := flagURL
	if url == "" {
		url = os.Getenv("RELAY_DATABASE_URL")
	}
	if url == "" && (embedded || os.Getenv("RELAY_EMBEDDED") == "true" || os.Getenv("RELAY_EMBEDDED") == "1") {
		url = "sqlite://./data/relay.db"
	}
	if url == "" {
		return "", errors.New("database URL is required (set --database-url, --embedded, or RELAY_DATABASE_URL)")
	}
	return url, nil
}

func addIdentityDatabaseFlags(cmd *cobra.Command, databaseURL *string, embedded *bool) {
	cmd.Flags().StringVar(databaseURL, "database-url", "", "Database URL (defaults to RELAY_DATABASE_URL env)")
	cmd.Flags().BoolVarP(embedded, "embedded", "e", false, "Use embedded SQLite database (defaults to ./data/relay.db)")
}

func newDomainClaimAddCommand() *cobra.Command {
	var (
		orgName     string
		domain      string
		databaseURL string
		embedded    bool
	)

	cmd := &cobra.Command{
		Use:   "add",
		Short: "Claim a domain for an organisation",
		Long: "Claim a domain for an organisation.\n\n" +
			"The organisation is created if it does not exist. Domains are trimmed " +
			"and lowercased, and must be bare domain names. Users with a matching " +
			"email domain enroll with the viewer role.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if orgName == "" {
				return errors.New("organisation name is required")
			}
			normalized, err := declarative.NormalizeDomain(domain)
			if err != nil {
				return err
			}
			url, err := resolveIdentityDatabaseURL(databaseURL, embedded)
			if err != nil {
				return err
			}
			s, err := store.Open(cmd.Context(), url)
			if err != nil {
				return fmt.Errorf("connecting to database: %w", err)
			}
			defer s.Close()

			ctx := cmd.Context()
			var (
				createdOrg     bool
				alreadyClaimed bool
			)
			err = s.InTx(ctx, func(tx gen.Querier) error {
				org, err := tx.GetOrganisationByName(ctx, orgName)
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						org, err = tx.CreateOrganisation(ctx, orgName)
						if err != nil {
							return fmt.Errorf("creating organisation: %w", err)
						}
						createdOrg = true
					} else {
						return fmt.Errorf("getting organisation: %w", err)
					}
				}
				existing, err := tx.GetDomainClaim(ctx, normalized)
				if err == nil {
					if existing.OrganisationID != org.ID {
						return fmt.Errorf("domain %q is already claimed by another organisation", normalized)
					}
					alreadyClaimed = true
					return nil
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("checking domain claim: %w", err)
				}
				if _, err := tx.CreateDomainClaim(ctx, gen.CreateDomainClaimParams{
					OrganisationID: org.ID,
					Domain:         normalized,
				}); err != nil {
					return fmt.Errorf("creating domain claim: %w", err)
				}
				return nil
			})
			if err != nil {
				return err
			}
			if createdOrg {
				cmd.Printf("Created organisation %q\n", orgName)
			}
			if alreadyClaimed {
				cmd.Printf("Domain %q is already claimed by organisation %q\n", normalized, orgName)
				return nil
			}
			cmd.Printf("Domain claim %q added to organisation %q\n", normalized, orgName)
			return nil
		},
	}

	cmd.Flags().StringVar(&orgName, "org", "", "Organisation name (required)")
	cmd.Flags().StringVar(&domain, "domain", "", "Domain name (required)")
	addIdentityDatabaseFlags(cmd, &databaseURL, &embedded)
	_ = cmd.MarkFlagRequired("org")
	_ = cmd.MarkFlagRequired("domain")

	return cmd
}

func newDomainClaimRemoveCommand() *cobra.Command {
	var (
		orgName     string
		domain      string
		databaseURL string
		embedded    bool
	)

	cmd := &cobra.Command{
		Use:   "remove",
		Short: "Release a domain claim from an organisation",
		RunE: func(cmd *cobra.Command, args []string) error {
			if orgName == "" {
				return errors.New("organisation name is required")
			}
			normalized, err := declarative.NormalizeDomain(domain)
			if err != nil {
				return err
			}
			url, err := resolveIdentityDatabaseURL(databaseURL, embedded)
			if err != nil {
				return err
			}
			s, err := store.Open(cmd.Context(), url)
			if err != nil {
				return fmt.Errorf("connecting to database: %w", err)
			}
			defer s.Close()

			ctx := cmd.Context()
			org, err := s.Queries().GetOrganisationByName(ctx, orgName)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("organisation %q not found", orgName)
				}
				return fmt.Errorf("getting organisation: %w", err)
			}
			_, err = s.Queries().DeleteDomainClaim(ctx, gen.DeleteDomainClaimParams{
				OrganisationID: org.ID,
				Domain:         normalized,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("domain claim %q not found for organisation %q", normalized, orgName)
				}
				return fmt.Errorf("removing domain claim: %w", err)
			}
			cmd.Printf("Domain claim %q removed from organisation %q\n", normalized, orgName)
			return nil
		},
	}

	cmd.Flags().StringVar(&orgName, "org", "", "Organisation name (required)")
	cmd.Flags().StringVar(&domain, "domain", "", "Domain name (required)")
	addIdentityDatabaseFlags(cmd, &databaseURL, &embedded)
	_ = cmd.MarkFlagRequired("org")
	_ = cmd.MarkFlagRequired("domain")

	return cmd
}

func newDomainClaimListCommand() *cobra.Command {
	var (
		orgName     string
		databaseURL string
		embedded    bool
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List domain claims for an organisation",
		RunE: func(cmd *cobra.Command, args []string) error {
			if orgName == "" {
				return errors.New("organisation name is required")
			}
			url, err := resolveIdentityDatabaseURL(databaseURL, embedded)
			if err != nil {
				return err
			}
			s, err := store.Open(cmd.Context(), url)
			if err != nil {
				return fmt.Errorf("connecting to database: %w", err)
			}
			defer s.Close()

			ctx := cmd.Context()
			org, err := s.Queries().GetOrganisationByName(ctx, orgName)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("organisation %q not found", orgName)
				}
				return fmt.Errorf("getting organisation: %w", err)
			}
			claims, err := s.Queries().ListDomainClaims(ctx, org.ID)
			if err != nil {
				return fmt.Errorf("listing domain claims: %w", err)
			}
			if len(claims) == 0 {
				cmd.Printf("No domain claims for organisation %q\n", orgName)
				return nil
			}
			for _, claim := range claims {
				cmd.Println(claim.Domain)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&orgName, "org", "", "Organisation name (required)")
	addIdentityDatabaseFlags(cmd, &databaseURL, &embedded)
	_ = cmd.MarkFlagRequired("org")

	return cmd
}

func newMemberGrantCommand() *cobra.Command {
	var (
		orgName     string
		username    string
		roleName    string
		databaseURL string
		embedded    bool
	)

	cmd := &cobra.Command{
		Use:   "grant",
		Short: "Grant an organisation role to an existing user",
		Long: "Grant or update an organisation role for an existing user.\n\n" +
			"The organisation and user must already exist. The role must be " +
			"available to the organisation, including built-in global roles.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if orgName == "" {
				return errors.New("organisation name is required")
			}
			if username == "" {
				return errors.New("username is required")
			}
			if roleName == "" {
				return errors.New("role name is required")
			}
			url, err := resolveIdentityDatabaseURL(databaseURL, embedded)
			if err != nil {
				return err
			}
			s, err := store.Open(cmd.Context(), url)
			if err != nil {
				return fmt.Errorf("connecting to database: %w", err)
			}
			defer s.Close()

			ctx := cmd.Context()
			org, err := s.Queries().GetOrganisationByName(ctx, orgName)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("organisation %q not found", orgName)
				}
				return fmt.Errorf("getting organisation: %w", err)
			}
			user, err := s.Queries().GetUserByUsername(ctx, username)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("user %q not found", username)
				}
				return fmt.Errorf("getting user: %w", err)
			}
			if _, err := s.Queries().GetRole(ctx, gen.GetRoleParams{
				OrganisationID: org.ID,
				Name:           roleName,
			}); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("role %q not found for organisation %q", roleName, orgName)
				}
				return fmt.Errorf("checking role: %w", err)
			}
			if _, err := s.Queries().UpsertMemberRole(ctx, gen.UpsertMemberRoleParams{
				OrganisationID: org.ID,
				UserID:         user.ID,
				RoleName:       roleName,
			}); err != nil {
				return fmt.Errorf("granting role: %w", err)
			}
			cmd.Printf("Granted role %q to user %q in organisation %q\n", roleName, username, orgName)
			return nil
		},
	}

	cmd.Flags().StringVar(&orgName, "org", "", "Organisation name (required)")
	cmd.Flags().StringVar(&username, "user", "", "Username (required)")
	cmd.Flags().StringVar(&roleName, "role", "", "Role name (required)")
	addIdentityDatabaseFlags(cmd, &databaseURL, &embedded)
	_ = cmd.MarkFlagRequired("org")
	_ = cmd.MarkFlagRequired("user")
	_ = cmd.MarkFlagRequired("role")

	return cmd
}
