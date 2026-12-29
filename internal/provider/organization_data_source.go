package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kirchDev/terraform-provider-linear/internal/client"
)

// NewOrganizationDataSource returns a new linear_organization data source.
func NewOrganizationDataSource() datasource.DataSource {
	return &standardDataSource{
		typeName: "organization",
		kind:     "organization",
		schema:   organizationDataSourceSchema,
		newModel: func() any { return &organizationDataSourceModel{} },
		read: func(ctx context.Context, c *client.Client, model any) error {
			return readOrganizationDataSource(ctx, c, model.(*organizationDataSourceModel))
		},
	}
}

type organizationDataSourceModel struct {
	ID                                       types.String  `tfsdk:"id"`
	Name                                     types.String  `tfsdk:"name"`
	URLKey                                   types.String  `tfsdk:"url_key"`
	LogoURL                                  types.String  `tfsdk:"logo_url"`
	UserCount                                types.Int64   `tfsdk:"user_count"`
	CreatedIssueCount                        types.Int64   `tfsdk:"created_issue_count"`
	RoadmapEnabled                           types.Bool    `tfsdk:"roadmap_enabled"`
	ReleasesEnabled                          types.Bool    `tfsdk:"releases_enabled"`
	CustomersEnabled                         types.Bool    `tfsdk:"customers_enabled"`
	SAMLEnabled                              types.Bool    `tfsdk:"saml_enabled"`
	SCIMEnabled                              types.Bool    `tfsdk:"scim_enabled"`
	CustomerCount                            types.Int64   `tfsdk:"customer_count"`
	FiscalYearStartMonth                     types.Float64 `tfsdk:"fiscal_year_start_month"`
	SuggestedBranchNameEnabled               types.Bool    `tfsdk:"suggested_branch_name_enabled"`
	GitBranchFormat                          types.String  `tfsdk:"git_branch_format"`
	GitLinkbackMessagesEnabled               types.Bool    `tfsdk:"git_linkback_messages_enabled"`
	GitLinkbackDescriptionsEnabled           types.Bool    `tfsdk:"git_linkback_descriptions_enabled"`
	GitPublicLinkbackMessagesEnabled         types.Bool    `tfsdk:"git_public_linkback_messages_enabled"`
	PullRequestIssueMode                     types.String  `tfsdk:"pull_request_issue_mode"`
	PullRequestTourEnabled                   types.Bool    `tfsdk:"pull_request_tour_enabled"`
	FeedEnabled                              types.Bool    `tfsdk:"feed_enabled"`
	DefaultHomeView                          types.String  `tfsdk:"default_home_view"`
	DefaultHomeViewTargetID                  types.String  `tfsdk:"default_home_view_target_id"`
	DefaultFeedSummarySchedule               types.String  `tfsdk:"default_feed_summary_schedule"`
	AIDiscussionSummariesEnabled             types.Bool    `tfsdk:"ai_discussion_summaries_enabled"`
	AIThreadSummariesEnabled                 types.Bool    `tfsdk:"ai_thread_summaries_enabled"`
	HIPAAComplianceEnabled                   types.Bool    `tfsdk:"hipaa_compliance_enabled"`
	SlackProjectChannelIntegrationID         types.String  `tfsdk:"slack_project_channel_integration_id"`
	SlackProjectChannelPrefix                types.String  `tfsdk:"slack_project_channel_prefix"`
	ProjectUpdateReminderFrequencyInWeeks    types.Float64 `tfsdk:"project_update_reminder_frequency_in_weeks"`
	ProjectUpdateRemindersDay                types.String  `tfsdk:"project_update_reminders_day"`
	ProjectUpdateRemindersHour               types.Float64 `tfsdk:"project_update_reminders_hour"`
	InitiativeUpdateReminderFrequencyInWeeks types.Float64 `tfsdk:"initiative_update_reminder_frequency_in_weeks"`
	InitiativeUpdateRemindersDay             types.String  `tfsdk:"initiative_update_reminders_day"`
	InitiativeUpdateRemindersHour            types.Float64 `tfsdk:"initiative_update_reminders_hour"`
	ReleaseChannel                           types.String  `tfsdk:"release_channel"`
}

func readOrganizationDataSource(ctx context.Context, c *client.Client, m *organizationDataSourceModel) error {
	const fields = `id name urlKey logoUrl userCount createdIssueCount
		roadmapEnabled releasesEnabled customersEnabled samlEnabled scimEnabled
	customerCount fiscalYearStartMonth suggestedBranchNameEnabled gitBranchFormat
	gitLinkbackMessagesEnabled gitLinkbackDescriptionsEnabled gitPublicLinkbackMessagesEnabled pullRequestIssueMode
	pullRequestTourEnabled feedEnabled defaultHomeView defaultHomeViewTargetId
	defaultFeedSummarySchedule aiDiscussionSummariesEnabled aiThreadSummariesEnabled hipaaComplianceEnabled
	slackProjectChannelIntegration { id } slackProjectChannelPrefix projectUpdateReminderFrequencyInWeeks projectUpdateRemindersDay
	projectUpdateRemindersHour initiativeUpdateReminderFrequencyInWeeks initiativeUpdateRemindersDay initiativeUpdateRemindersHour
	releaseChannel`

	doc := "query organization {\n  organization { " + fields + " }\n}"
	var data map[string]json.RawMessage
	if err := c.Query(ctx, doc, nil, &data); err != nil {
		return err
	}
	var a struct {
		organizationAttributes
		UserCount         int64  `json:"userCount"`
		CreatedIssueCount int64  `json:"createdIssueCount"`
		SAMLEnabled       bool   `json:"samlEnabled"`
		SCIMEnabled       bool   `json:"scimEnabled"`
		CustomerCount     int64  `json:"customerCount"`
		ReleaseChannel    string `json:"releaseChannel"`
	}
	if err := decodeField(data, "organization", &a); err != nil {
		return err
	}

	if a.ID == "" {
		return fmt.Errorf("the Linear API did not return a workspace ID")
	}
	m.ID = types.StringValue(a.ID)
	m.CustomerCount = types.Int64Value(a.CustomerCount)
	m.FiscalYearStartMonth = types.Float64Value(a.FiscalYearStartMonth)
	m.SuggestedBranchNameEnabled = types.BoolValue(a.SuggestedBranchNameEnabled)
	m.GitBranchFormat = types.StringPointerValue(a.GitBranchFormat)
	m.GitLinkbackMessagesEnabled = types.BoolValue(a.GitLinkbackMessagesEnabled)
	m.GitLinkbackDescriptionsEnabled = types.BoolValue(a.GitLinkbackDescriptionsEnabled)
	m.GitPublicLinkbackMessagesEnabled = types.BoolValue(a.GitPublicLinkbackMessagesEnabled)
	m.PullRequestIssueMode = types.StringValue(a.PullRequestIssueMode)
	m.PullRequestTourEnabled = types.BoolValue(a.PullRequestTourEnabled)
	m.FeedEnabled = types.BoolValue(a.FeedEnabled)
	m.DefaultHomeView = types.StringPointerValue(a.DefaultHomeView)
	m.DefaultHomeViewTargetID = types.StringPointerValue(a.DefaultHomeViewTargetID)
	m.DefaultFeedSummarySchedule = types.StringPointerValue(a.DefaultFeedSummarySchedule)
	m.AIDiscussionSummariesEnabled = types.BoolValue(a.AIDiscussionSummariesEnabled)
	m.AIThreadSummariesEnabled = types.BoolValue(a.AIThreadSummariesEnabled)
	m.HIPAAComplianceEnabled = types.BoolValue(a.HIPAAComplianceEnabled)
	m.SlackProjectChannelIntegrationID = refID(a.SlackProjectChannelIntegration)
	m.SlackProjectChannelPrefix = types.StringValue(a.SlackProjectChannelPrefix)
	m.ProjectUpdateReminderFrequencyInWeeks = types.Float64PointerValue(a.ProjectUpdateReminderFrequencyInWeeks)
	m.ProjectUpdateRemindersDay = types.StringValue(a.ProjectUpdateRemindersDay)
	m.ProjectUpdateRemindersHour = types.Float64Value(a.ProjectUpdateRemindersHour)
	m.InitiativeUpdateReminderFrequencyInWeeks = types.Float64PointerValue(a.InitiativeUpdateReminderFrequencyInWeeks)
	m.InitiativeUpdateRemindersDay = types.StringValue(a.InitiativeUpdateRemindersDay)
	m.InitiativeUpdateRemindersHour = types.Float64Value(a.InitiativeUpdateRemindersHour)
	m.ReleaseChannel = types.StringValue(a.ReleaseChannel)
	m.Name = types.StringValue(a.Name)
	m.URLKey = types.StringValue(a.URLKey)
	m.LogoURL = types.StringPointerValue(a.LogoURL)
	m.UserCount = types.Int64Value(a.UserCount)
	m.CreatedIssueCount = types.Int64Value(a.CreatedIssueCount)
	m.RoadmapEnabled = types.BoolValue(a.RoadmapEnabled)
	m.ReleasesEnabled = types.BoolValue(a.ReleasesEnabled)
	m.CustomersEnabled = types.BoolValue(a.CustomersEnabled)
	m.SAMLEnabled = types.BoolValue(a.SAMLEnabled)
	m.SCIMEnabled = types.BoolValue(a.SCIMEnabled)
	return nil
}

func organizationDataSourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Reads the Linear workspace the API key belongs to. Takes no arguments — the key " +
			"determines the workspace.\n\n" +
			"Use it to branch a configuration on what the workspace has enabled, e.g. only declaring " +
			"`linear_customer_tier` resources when `customers_enabled` is true.",
		Attributes: map[string]schema.Attribute{
			"customer_count":                                schema.Int64Attribute{MarkdownDescription: "Number of customers in this workspace.", Computed: true},
			"fiscal_year_start_month":                       schema.Float64Attribute{MarkdownDescription: "First month of the workspace fiscal year, as returned by Linear.", Computed: true},
			"suggested_branch_name_enabled":                 schema.BoolAttribute{MarkdownDescription: "Whether Linear suggests branch names.", Computed: true},
			"git_branch_format":                             schema.StringAttribute{MarkdownDescription: "Format used when suggesting branch names.", Computed: true},
			"git_linkback_messages_enabled":                 schema.BoolAttribute{MarkdownDescription: "Whether Linear writes linkback messages on linked pull requests.", Computed: true},
			"git_linkback_descriptions_enabled":             schema.BoolAttribute{MarkdownDescription: "Whether Linear writes linkbacks in pull request descriptions.", Computed: true},
			"git_public_linkback_messages_enabled":          schema.BoolAttribute{MarkdownDescription: "Whether Linear writes linkback messages in public repositories.", Computed: true},
			"pull_request_issue_mode":                       schema.StringAttribute{MarkdownDescription: "How linked pull requests create issues.", Computed: true},
			"pull_request_tour_enabled":                     schema.BoolAttribute{MarkdownDescription: "Whether the pull request tour is enabled.", Computed: true},
			"feed_enabled":                                  schema.BoolAttribute{MarkdownDescription: "Whether this workspace uses the feed.", Computed: true},
			"default_home_view":                             schema.StringAttribute{MarkdownDescription: "Default view shown on opening the workspace.", Computed: true},
			"default_home_view_target_id":                   schema.StringAttribute{MarkdownDescription: "UUID of the workspace’s default home view target.", Computed: true},
			"default_feed_summary_schedule":                 schema.StringAttribute{MarkdownDescription: "Default feed summary schedule.", Computed: true},
			"ai_discussion_summaries_enabled":               schema.BoolAttribute{MarkdownDescription: "Whether AI summaries for discussions are enabled.", Computed: true},
			"ai_thread_summaries_enabled":                   schema.BoolAttribute{MarkdownDescription: "Whether AI summaries for comment threads are enabled.", Computed: true},
			"hipaa_compliance_enabled":                      schema.BoolAttribute{MarkdownDescription: "Whether Linear reports HIPAA compliance mode as enabled.", Computed: true},
			"slack_project_channel_integration_id":          schema.StringAttribute{MarkdownDescription: "UUID of the integration used to create Slack channels for projects.", Computed: true},
			"slack_project_channel_prefix":                  schema.StringAttribute{MarkdownDescription: "Default prefix of Slack channels for projects.", Computed: true},
			"project_update_reminder_frequency_in_weeks":    schema.Float64Attribute{MarkdownDescription: "Interval between project update reminders, in weeks.", Computed: true},
			"project_update_reminders_day":                  schema.StringAttribute{MarkdownDescription: "Day chosen for project update reminders.", Computed: true},
			"project_update_reminders_hour":                 schema.Float64Attribute{MarkdownDescription: "Hour chosen for project update reminders.", Computed: true},
			"initiative_update_reminder_frequency_in_weeks": schema.Float64Attribute{MarkdownDescription: "Interval between initiative update reminders, in weeks.", Computed: true},
			"initiative_update_reminders_day":               schema.StringAttribute{MarkdownDescription: "Day chosen for initiative update reminders.", Computed: true},
			"initiative_update_reminders_hour":              schema.Float64Attribute{MarkdownDescription: "Hour chosen for initiative update reminders.", Computed: true},
			"release_channel":                               schema.StringAttribute{MarkdownDescription: "Release channel used by the workspace.", Computed: true},
			"id": schema.StringAttribute{
				MarkdownDescription: "UUID of the workspace.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name of the workspace.",
				Computed:            true,
			},
			"url_key": schema.StringAttribute{
				MarkdownDescription: "URL slug of the workspace — the `<key>` in `linear.app/<key>`.",
				Computed:            true,
			},
			"logo_url": schema.StringAttribute{
				MarkdownDescription: "URL of the workspace logo.",
				Computed:            true,
			},
			"user_count": schema.Int64Attribute{
				MarkdownDescription: "How many users the workspace has.",
				Computed:            true,
			},
			"created_issue_count": schema.Int64Attribute{
				MarkdownDescription: "How many issues have been created in the workspace.",
				Computed:            true,
			},
			"roadmap_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether Initiatives are enabled. Linear renamed the feature to " +
					"Initiatives; its API still calls the field `roadmapEnabled`, the name it shipped under.",
				Computed: true,
			},
			"releases_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether releases are enabled — the prerequisite for `linear_release_pipeline`.",
				Computed:            true,
			},
			"customers_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether Linear Customers is enabled — the prerequisite for " +
					"`linear_customer_status` and `linear_customer_tier`.",
				Computed: true,
			},
			"saml_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether SAML single sign-on is enabled.",
				Computed:            true,
			},
			"scim_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether SCIM user provisioning is enabled.",
				Computed:            true,
			},
		},
	}
}
