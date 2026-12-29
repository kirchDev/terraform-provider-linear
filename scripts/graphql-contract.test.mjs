// Deliberate regressions against the same pinned schema as the mock suite.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { buildSchema } from 'graphql';
import {
  checkCatalog,
  checkMutationInputs,
  createContract
} from './graphql-contract.mjs';

const schema = buildSchema(readFileSync('.linear-schema.graphql', 'utf8'));

function check(query, variables = {}) {
  const gate = createContract(schema);
  gate.checkRequest({ query, variables });
  return gate;
}

function reject(pattern, query, variables) {
  const gate = check(query, variables);
  assert.match([...gate.errors].join('\n'), pattern, query);
}

test('unpublished fields always fail on public reads', () => {
  reject(
    /ipRestrictions/,
    'query organization { organization { id name ipRestrictions } }'
  );
  reject(
    /joinByDefault/,
    'query administrableTeams { administrableTeams { nodes { id joinByDefault } } }'
  );
  reject(
    /joinByDefault/,
    'query teamMemberships { teamMemberships { nodes { team { joinByDefault } } } }'
  );
  reject(/joinByDefault/, 'query team { team(id:"t") { id joinByDefault } }');
  reject(/slackNewIssue/, 'query team { team(id:"t") { id slackNewIssue } }');
});

test('one migration write has a fixed operation, input shape and boolean type', () => {
  const doc =
    'mutation organizationUpdate($input: OrganizationUpdateInput!) { organizationUpdate(input: $input) { success } }';
  const variables = { input: { customersEnabled: false } };
  const allowed = check(doc, variables);
  assert.equal(allowed.errors.size, 0);
  assert.deepEqual(
    [...allowed.exceptions],
    ['OrganizationUpdateInput.customersEnabled']
  );
  assert.deepEqual(variables, { input: { customersEnabled: false } });
  reject(
    /customersEnabled/,
    doc.replace('mutation organizationUpdate', 'mutation wrong'),
    variables
  );
  reject(
    /customersEnabled/,
    doc.replace('{ organizationUpdate', '{ alias: organizationUpdate'),
    variables
  );
  reject(/customersEnabled/, doc, { input: { customersEnabled: 'false' } });
  reject(/customersEnabled/, doc, {
    input: { customersEnabled: true, name: 'extra' }
  });
  reject(/workingDays/, doc, { input: { workingDays: [1] } });
});

test('the display exception applies only to the exact full preservation read', () => {
  const names = createContract(schema)
    .preferenceFields.map(({ name }) =>
      name.endsWith('LabelGroupColumns') ? name + ' { id active }' : name
    )
    .sort();
  const doc = (fields) =>
    `query viewPreferencesForMerge($id:String!) { customView(id:$id) {
    id organizationViewPreferences { id type viewType preferences { ` +
    fields +
    ` } }
  } }`;
  const full = doc(names.join(' '));
  const variables = { id: 'view' };
  const allowed = check(full, variables);
  assert.deepEqual([...allowed.errors], []);
  assert.equal(allowed.preserved.size, 5);
  reject(/projectZoomLevel/, doc('projectZoomLevel'), variables);
  reject(
    /projectZoomLevel/,
    full.replace('viewPreferencesForMerge', 'viewPreferencesForLookup'),
    variables
  );
  reject(
    /projectZoomLevel/,
    full.replace('organizationViewPreferences', 'userViewPreferences'),
    variables
  );
  reject(
    /projectZoomLevel/,
    full.replace('projectZoomLevel', 'old: projectZoomLevel'),
    variables
  );
  // Matching the length of the complete selection is insufficient.
  reject(
    /projectZoomLevel/,
    full.replace(' layout ', ' projectZoomLevel '),
    variables
  );
  reject(
    /deprecated fields/,
    'query viewPreferenceFields($includeDeprecated:Boolean!){ __type(name:"ViewPreferencesValues"){ fields(includeDeprecated:$includeDeprecated){name} } }',
    { includeDeprecated: true }
  );
});

test('the gate checks variable deprecations, including nested input objects', () => {
  const doc =
    'query teams($filter: TeamFilter) { teams(filter:$filter) { nodes { id } } }';
  reject(/Deprecated input TeamFilter.private/, doc, {
    filter: { private: { eq: false } }
  });
  reject(/Deprecated input TeamFilter.private/, doc, {
    filter: { or: [{ private: { eq: true } }] }
  });
  const update =
    'mutation teamUpdate($input:TeamUpdateInput!){ teamUpdate(id:"t",input:$input){success} }';
  reject(/Deprecated input TeamUpdateInput.slackIssueComments/, update, {
    input: { slackIssueComments: true }
  });
  assert.equal(check(update, { input: { private: false } }).errors.size, 0);
});

test('catalog projection checks both scalar and parent nullability', () => {
  const errors = new Set();
  checkCatalog(
    schema,
    {
      'Query.integrations': [
        {
          field: 'service',
          kind: 'Boolean',
          nonNullValue: true,
          nonNullParent: false
        },
        {
          field: 'organization.id',
          kind: 'String',
          nonNullValue: true,
          nonNullParent: false
        },
        {
          field: 'team.id',
          kind: 'String',
          nonNullValue: false,
          nonNullParent: false
        },
        {
          field: 'unknown',
          kind: 'String',
          nonNullValue: false,
          nonNullParent: false
        }
      ]
    },
    errors
  );
  assert.equal(errors.size, 4);
});

test('unmapped inputs and wrong builder values fail independently of complete requests', () => {
  const errors = new Set();
  const samples = [
    {
      attribute: 'linear_emoji.name',
      operation: 'emojiCreate',
      field: 'name',
      value: true
    },
    {
      attribute: 'linear_emoji.invalid',
      operation: 'emojiCreate',
      field: 'unknown',
      value: 'x'
    }
  ];
  checkMutationInputs(schema, ['emojiCreate'], new Set(), samples, errors);
  const messages = [...errors].join('\n');
  assert.match(messages, /linear_emoji.name -> emojiCreate.name/);
  assert.match(messages, /No public input mapping/);
  assert.match(messages, /No input fixture for emojiCreate.url/);
  assert.doesNotMatch(messages, /emojiCreate.id/);
});
