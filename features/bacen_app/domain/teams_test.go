package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// E2: names are 2–80 characters after trimming.
func TestValidateTeamName(t *testing.T) {
	assert.Empty(t, ValidateTeamName(CleanTeamName("  Escritório   Exemplo ")))
	assert.Equal(t, "Escritório Exemplo", CleanTeamName("  Escritório   Exemplo "))
	assert.Contains(t, ValidateTeamName(CleanTeamName("   ")), "name")
	assert.Contains(t, ValidateTeamName("A"), "name")
	assert.Empty(t, ValidateTeamName(strings.Repeat("é", 80)))
	assert.Contains(t, ValidateTeamName(strings.Repeat("é", 81)), "name")
}

// E6, E-D12: the team keeps an admin while it has members.
func TestCheckKeepsAdmin(t *testing.T) {
	team := []Member{{AccountID: 1, Role: RoleAdmin}, {AccountID: 2, Role: RoleMembro}}
	assert.ErrorIs(t, CheckKeepsAdmin(team, 1, ""), ErrLastAdmin, "the only admin leaves")
	assert.ErrorIs(t, CheckKeepsAdmin(team, 1, RoleMembro), ErrLastAdmin, "the only admin is demoted")
	assert.NoError(t, CheckKeepsAdmin(team, 2, ""), "a member leaves")
	assert.NoError(t, CheckKeepsAdmin(team, 2, RoleAdmin), "a member is promoted")
	assert.NoError(t, CheckKeepsAdmin([]Member{{AccountID: 1, Role: RoleAdmin}}, 1, ""), "the last person leaves")
	two := append(team, Member{AccountID: 3, Role: RoleAdmin})
	assert.NoError(t, CheckKeepsAdmin(two, 1, ""), "another admin remains")
}
