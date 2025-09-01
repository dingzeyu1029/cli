package api

type Organization struct {
	Login string
}

func CurrentLoginName(client *Client, hostname string) (string, error) {
	var query struct {
		Viewer struct {
			Login string
		}
	}
	err := client.Query(hostname, "UserCurrent", &query, nil)
	return query.Viewer.Login, err
}

func CurrentLoginNameAndOrgs(client *Client, hostname string) (string, []string, error) {
	var query struct {
		Viewer struct {
			Login         string
			Organizations struct {
				Nodes []Organization
			} `graphql:"organizations(first: 100)"`
		}
	}
	err := client.Query(hostname, "UserCurrent", &query, nil)
	if err != nil {
		return "", nil, err
	}
	orgNames := []string{}
	for _, org := range query.Viewer.Organizations.Nodes {
		orgNames = append(orgNames, org.Login)
	}
	return query.Viewer.Login, orgNames, nil
}

func CurrentUserID(client *Client, hostname string) (string, error) {
	var query struct {
		Viewer struct {
			ID string
		}
	}
	err := client.Query(hostname, "UserCurrent", &query, nil)
	return query.Viewer.ID, err
}

func CurrentUserNameAndEmail(client *Client, hostname string) (string, string, error) {
	var query struct {
		Viewer struct {
			Login string
			Name  string
			Email string
		}
	}
	err := client.Query(hostname, "UserNameAndEmail", &query, nil)
	if err != nil {
		return "", "", err
	}
	
	// Prioritize login name over display name for Git commits
	name := query.Viewer.Login
	if name == "" {
		name = query.Viewer.Name // Fallback to display name if login is somehow empty
	}
	
	// If email is empty from GraphQL, try to get primary email from REST API
	email := query.Viewer.Email
	if email == "" {
		primaryEmail, emailErr := CurrentUserPrimaryEmail(client, hostname)
		if emailErr == nil {
			email = primaryEmail
		}
		// If we can't get email, that's OK - we'll continue with empty email
	}
	
	return name, email, nil
}

// UserEmail represents an email address from the GitHub API
type UserEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

func CurrentUserPrimaryEmail(client *Client, hostname string) (string, error) {
	var emails []UserEmail
	err := client.REST(hostname, "GET", "user/emails", nil, &emails)
	if err != nil {
		return "", err
	}
	
	// Find the primary email
	for _, email := range emails {
		if email.Primary && email.Verified {
			return email.Email, nil
		}
	}
	
	return "", nil // No primary email found
}
