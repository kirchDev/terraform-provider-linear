package provider

import "github.com/hashicorp/terraform-plugin-framework/datasource"

var agentSkillColumns = catalogColumns{
	{"id", "id", columnString | nonNullValue, "UUID of the agent skill."},
	{"title", "title", columnString | nonNullValue, "Display title of the skill."},
	{"description", "description", columnString, "Short description of what the skill does."},
	{"slug_id", "slugId", columnString | nonNullValue, "Human-readable identifier."},
	{"team_id", "teamId", columnString, "Team UUID, when the skill belongs to a team."},
	{"owner_id", "owner.id", columnString | nonNullParent | nonNullValue, "UUID of the skill owner."},
	{"shared", "shared", columnBool | nonNullValue, "Whether the skill is shared."},
	{"inherited_from_id", "inheritedFrom.id", columnString | nonNullValue, "UUID of the source skill, if inherited."},
	{"color", "color", columnString, "Skill icon color."},
	{"icon", "icon", columnString, "Skill icon."},
	{"archived_at", "archivedAt", columnString, "Archival timestamp, if any."},
}

// NewAgentSkillDataSource returns the linear_agent_skill data source.
func NewAgentSkillDataSource() datasource.DataSource {
	return catalog("agent_skill", "agentSkill", byID, agentSkillColumns,
		"Reads a Linear agent skill by UUID. Skill bodies are not requested. This lookup returns ownership and sharing metadata.")
}

// NewAgentSkillsDataSource returns the linear_agent_skills data source.
func NewAgentSkillsDataSource() datasource.DataSource {
	return catalog("agent_skills", "agentSkills", pageCollection, agentSkillColumns,
		"Lists visible agent skills. Skill bodies are not requested. This lookup returns ownership and sharing metadata.")
}
