// Check the documents and variables the provider actually sends to its local
// acceptance-test servers. This script never connects to a Linear workspace.
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import {
  existsSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  assertValidSchema,
  buildSchema,
  getNamedType,
  isCompositeType,
  isEnumType
} from 'graphql';
import {
  createContract,
  checkCatalog,
  checkMutationInputs
} from './graphql-contract.mjs';

const [sdk, , checksum] = readFileSync(
  new URL('./linear-sdk.txt', import.meta.url),
  'utf8'
)
  .trim()
  .split(/\s+/);
const candidate = process.argv[2] === '--candidate';
if (process.argv.length > (candidate ? 3 : 2)) {
  throw new Error('Usage: node scripts/check-graphql.mjs [--candidate]');
}
const schemaFile = '.linear-schema.graphql';
if (!existsSync(schemaFile)) {
  throw new Error(
    'Fetch the published SDK schema with bash scripts/fetch-schema.sh --pinned first.'
  );
}
const sdl = readFileSync(schemaFile);
const digest = createHash('sha256').update(sdl).digest('hex');
if (!candidate && digest !== checksum) {
  throw new Error(
    'Linear SDK schema checksum mismatch. Run bash scripts/fetch-schema.sh --pinned or pass --candidate to review another schema.'
  );
}
console.log(
  'Linear SDK',
  candidate ? 'candidate' : sdk,
  'schema sha256',
  digest
);
const schema = buildSchema(sdl.toString('utf8'));
assertValidSchema(schema);

const {
  preferenceFields,
  documents,
  errors,
  operations,
  selections,
  mutationInputs,
  exceptions,
  preserved,
  checkRequest
} = createContract(schema);

// Keep the lightweight Go tests independent of the full schema file and
// compare their field snapshots to this SDK release in the contract gate.
function checkSnapshot(file, constant, typeName) {
  const go = readFileSync(join('internal/provider', file), 'utf8');
  const body = go.split('const ' + constant + ' = `')[1]?.split('`')[0];
  const actual = body?.trim().split(/\s+/).sort();
  const type = schema.getType(typeName);
  const expected = isEnumType(type)
    ? type
        .getValues()
        .map((value) => value.name)
        .sort()
    : Object.values(type.getFields())
        .map((field) => {
          const composite =
            typeName !== 'Query' && isCompositeType(getNamedType(field.type));
          return field.name + (composite ? '{' + field.type + '}' : '');
        })
        .sort();
  if (actual?.join(' ') !== expected.join(' '))
    errors.add(file + ' has an outdated ' + typeName + ' snapshot');
}

checkSnapshot('acctest_helpers_test.go', 'queryTypeFields', 'Query');
checkSnapshot('team_resource_test.go', 'teamTypeFields', 'Team');
checkSnapshot(
  'workspace_settings_resource_test.go',
  'organizationTypeFields',
  'Organization'
);
checkSnapshot(
  'workspace_settings_resource_test.go',
  'organizationSecuritySettingsInputFields',
  'OrganizationSecuritySettingsInput'
);
checkSnapshot(
  'workspace_settings_resource_test.go',
  'userRoleTypeValues',
  'UserRoleType'
);
checkSnapshot(
  'git_automation_state_resource_test.go',
  'gitAutomationStateTypeFields',
  'GitAutomationState'
);
checkSnapshot(
  'git_automation_state_resource_test.go',
  'gitAutomationStatePayloadFields',
  'GitAutomationStatePayload'
);

// Inspect the selected root fields themselves. A named operation can select
// multiple roots and its name need not match any particular field.
function checkCoverage(samples) {
  const reads = `administrableTeams agentSkill agentSkills applicationInfo archivedIntegrations
    auditEntryTypes customView customViewHasSubscribers customViews customerStatus customerStatuses
    customerTier customerTiers emailIntakeAddress emailIntakeAddresses emoji emojis entityExternalLink
    initiative initiativeLabel initiativeLabels integration integrationHasScopes integrationTemplate
    integrationTemplates integrations integrationsSettings issueLabel issueLabels issuePriorityValues jiraProject jiraProjects
    organization organizationInvite organizationInvites project projectLabel projectLabels
    projectStatus projectStatuses quotas releasePipeline releasePipelines releaseStage releaseStages
    slaConfigurations team teamMembership teamMemberships teamPinnedResources teamResourceSections
    teams template templateSearch templates templatesForIntegration timeSchedule timeSchedules triageResponsibilities
    triageResponsibility user users viewer webhook webhooks workflowState workflowStates
    workspacePinnedResources workspaceResourceSections`;
  for (const field of reads.split(/\s+/)) {
    if (!selections.has('Query.' + field))
      errors.add('No mock request for Query.' + field);
  }

  for (const field of [
    'Team.gitAutomationStates',
    'GitAutomationState.archivedAt',
    'ReleasePipeline.stages',
    'Organization.loops',
    'CustomView.organizationViewPreferences'
  ]) {
    if (!selections.has(field)) errors.add('No mock request for ' + field);
  }
  for (const name of [
    'viewPreferencesForMerge',
    'viewPreferencesForLookup',
    'managedViewPreferences',
    'viewPreferenceFields',
    'viewPreferenceFieldsForMerge'
  ]) {
    if (!operations.has(name)) errors.add('No mock request for ' + name);
  }
  const required = ['organizationUpdate', 'userChangeRole'];
  for (const entity of [
    'agentSkill',
    'customView',
    'customerStatus',
    'customerTier',
    'emailIntakeAddress',
    'emoji',
    'gitAutomationState',
    'gitAutomationTargetBranch',
    'initiativeLabel',
    'integrationTemplate',
    'integrationsSettings',
    'issueLabel',
    'projectLabel',
    'projectStatus',
    'releasePipeline',
    'releaseStage',
    'team',
    'teamMembership',
    'teamPinnedResource',
    'teamResourceSection',
    'template',
    'timeSchedule',
    'triageResponsibility',
    'viewPreferences',
    'webhook',
    'workflowState',
    'workspacePinnedResource',
    'workspaceResourceSection'
  ]) {
    required.push(entity + 'Create');
    if (!['emoji', 'integrationTemplate'].includes(entity))
      required.push(entity + 'Update');
    if (entity !== 'integrationsSettings') {
      const verb = [
        'projectStatus',
        'releasePipeline',
        'releaseStage',
        'workflowState'
      ].includes(entity)
        ? 'Archive'
        : 'Delete';
      required.push(entity + verb);
    }
  }
  for (const name of required) {
    if (!selections.has('Mutation.' + name))
      errors.add('No mock request for Mutation.' + name);
  }
  return checkMutationInputs(schema, required, mutationInputs, samples, errors);
}

execFileSync(
  process.execPath,
  ['--test', 'scripts/graphql-contract.test.mjs'],
  { stdio: 'inherit' }
);
// These fixtures withdraw historical fields between CLI invocations.
// Keep their traffic separate so the public contract still rejects
// every one of those unpublished selections.
execFileSync(
  'go',
  [
    'test',
    '-count=1',
    '-v',
    '-timeout=5m',
    '-run',
    '^Test(LegacySavedPlan|PartialLegacyWithdrawal)$',
    './internal/provider'
  ],
  {
    env: { ...process.env, LINEAR_TOKEN: '', LINEAR_ENDPOINT: '', TF_ACC: '1' },
    stdio: 'inherit'
  }
);
const dir = mkdtempSync(join(tmpdir(), 'linear-mock-contracts-'));
try {
  execFileSync(
    'go',
    [
      'test',
      '-count=1',
      '-timeout=15m',
      '-run',
      '^TestAcc|^TestIntegrationSettingsRequireUniqueDestination$|^TestPublicMutationInputs$',
      './internal/provider'
    ],
    {
      env: {
        ...process.env,
        LINEAR_TOKEN: '',
        LINEAR_ENDPOINT: '',
        TF_ACC: '1',
        LINEAR_MOCK_CONTRACT_DIR: dir,
        LINEAR_MOCK_PREFERENCE_FIELDS: JSON.stringify(preferenceFields)
      },
      stdio: 'inherit'
    }
  );
  const catalog = JSON.parse(readFileSync(join(dir, 'catalog.json'), 'utf8'));
  checkCatalog(schema, catalog, errors);
  const fixtures = readdirSync(dir).filter((name) =>
    name.startsWith('request-')
  );
  for (const file of fixtures) {
    checkRequest(JSON.parse(readFileSync(join(dir, file), 'utf8')));
  }
  const samples = JSON.parse(readFileSync(join(dir, 'inputs.json'), 'utf8'));
  const inputs = checkCoverage(samples);
  console.log(
    inputs.size,
    'public input fields checked through mock requests and Terraform attribute samples'
  );
  console.log(
    Object.keys(catalog).length,
    'catalog and Home projections checked against the public schema'
  );
  if (process.env.LINEAR_MOCK_REPORT === '1') {
    // Deliberately report field names only, never raw variables or requests.
    console.log(
      'Mock fields',
      JSON.stringify({
        selections: [...selections].sort(),
        inputs: [...mutationInputs].sort(),
        mappings: samples
          .map(({ attribute, operation, field }) => [
            attribute,
            operation,
            field
          ])
          .sort()
      })
    );
  }
  console.log(
    fixtures.length,
    'mock requests,',
    documents.size,
    'documents,',
    operations.size,
    'named operations'
  );
  for (const name of [...exceptions].sort())
    console.log('Compatibility field outside public SDL:', name);
  if (preserved.size)
    console.log(
      'Deprecated display fields preserved in full reads:',
      [...preserved].sort().join(', ')
    );
  if (errors.size) throw new Error([...errors].sort().join('\n'));
} finally {
  rmSync(dir, { recursive: true, force: true });
}
