// Static checks for the documents and variables received by the local mock.
// No headers, credentials, user workspaces or live introspection are needed.
import {
  NoDeprecatedCustomRule,
  TypeInfo,
  getNamedType,
  getVariableValues,
  isEnumType,
  isInputObjectType,
  isListType,
  isNonNullType,
  isObjectType,
  isScalarType,
  parse,
  print,
  typeFromAST,
  validate,
  visit,
  visitWithTypeInfo
} from 'graphql';

// The old settings are deprecated on the returned objects, even where an
// input still exists without an input-level deprecation directive.
const obsoleteInputs = new Set([
  'IntegrationsSettingsCreateInput.slackIssueCreated',
  'IntegrationsSettingsUpdateInput.slackIssueCreated',
  'TeamUpdateInput.slackIssueComments',
  'TeamUpdateInput.slackIssueStatuses',
  'TeamUpdateInput.slackNewIssue'
]);

function checkInput(type, value, fail) {
  if (!type || value == null) return;
  if (isNonNullType(type)) return checkInput(type.ofType, value, fail);
  if (isListType(type)) {
    for (const item of Array.isArray(value) ? value : [value])
      checkInput(type.ofType, item, fail);
  } else if (isEnumType(type)) {
    if (type.getValue(value)?.deprecationReason)
      fail('Deprecated enum value ' + type.name + '.' + value);
  } else if (isInputObjectType(type)) {
    for (const [key, item] of Object.entries(value)) {
      const field = type.getFields()[key];
      if (!field) continue; // Variable coercion reports unknown keys.
      const path = type.name + '.' + key;
      if (
        field.deprecationReason ||
        /^\s*\[deprecated\]/i.test(field.description ?? '') ||
        obsoleteInputs.has(path)
      ) {
        fail('Deprecated input ' + path);
      }
      checkInput(field.type, item, fail);
    }
  }
}

function introspectionType(type) {
  if (isNonNullType(type) || isListType(type)) {
    return {
      kind: isNonNullType(type) ? 'NON_NULL' : 'LIST',
      ofType: introspectionType(type.ofType)
    };
  }
  const kind = isScalarType(type)
    ? 'SCALAR'
    : isEnumType(type)
      ? 'ENUM'
      : isObjectType(type)
        ? 'OBJECT'
        : 'INTERFACE';
  return { kind, name: type.name };
}

const legacyCustomerMutation = print(
  parse(`mutation organizationUpdate($input: OrganizationUpdateInput!) {
  organizationUpdate(input: $input) { success }
}`)
);

const preservedKeys = new Set([
  'projectGroupOrdering',
  'projectZoomLevel',
  'focusViewGrouping',
  'focusViewOrdering',
  'focusViewOrderingDirection'
]);

// Full replacements must keep display overrides owned by other clients.
// Compare the whole query, including the path, operation name and each
// selection, so an unrelated query cannot borrow the deprecation exception.
function fullPreferenceRead(fields) {
  const keys = fields
    .map(({ name }) =>
      ['projectLabelGroupColumns', 'initiativeLabelGroupColumns'].includes(name)
        ? name + ' { id active }'
        : name
    )
    .sort();
  return print(
    parse(
      `query viewPreferencesForMerge($id: String!) {
    customView(id: $id) { id organizationViewPreferences { id type viewType preferences { ` +
        keys.join(' ') +
        ` } } }
  }`
    )
  );
}

export function createContract(schema) {
  const preferenceFields = Object.values(
    schema.getType('ViewPreferencesValues').getFields()
  ).map((field) => ({
    name: field.name,
    deprecated: Boolean(field.deprecationReason),
    type: introspectionType(field.type)
  }));
  const mergeQuery = fullPreferenceRead(preferenceFields);
  const documents = new Map();
  const errors = new Set();
  const operations = new Set();
  const selections = new Set();
  const mutationInputs = new Set();
  const exceptions = new Set();
  const preserved = new Set();

  function compile(query) {
    const ast = parse(query);
    const operation = ast.definitions[0];
    const name = operation.name?.value;
    if (
      !name ||
      ast.definitions.length !== 1 ||
      operation.kind !== 'OperationDefinition'
    )
      throw new Error('Expected one named provider operation');
    const printed = print(ast);
    const fullRead = printed === mergeQuery;
    const info = new TypeInfo(schema);
    const allowed = new WeakSet();
    visit(
      ast,
      visitWithTypeInfo(info, {
        Field(node) {
          const parent = info.getParentType()?.name;
          const key = node.name.value;
          const field = parent + '.' + key;
          if (
            info.getFieldDef() &&
            !key.startsWith('__') &&
            !parent.startsWith('__')
          )
            selections.add(field);
          if (
            fullRead &&
            parent === 'ViewPreferencesValues' &&
            info.getFieldDef()?.deprecationReason &&
            preservedKeys.has(key)
          ) {
            allowed.add(node);
            preserved.add(field);
          }
        }
      })
    );
    // No unknown field is stripped. This includes every public read,
    // lists, nested objects and the full preference preservation query.
    for (const error of validate(schema, ast))
      errors.add(name + ': ' + error.message);
    for (const error of validate(schema, ast, [NoDeprecatedCustomRule])) {
      if (error.nodes?.length && error.nodes.every((node) => allowed.has(node)))
        continue;
      errors.add(name + ': ' + error.message);
    }
    operations.add(name);
    return { operation, name, legacy: printed === legacyCustomerMutation };
  }

  function checkRequest({ query, variables = {} }) {
    if (!documents.has(query)) documents.set(query, compile(query));
    const { operation, name, legacy } = documents.get(query);
    const fail = (message) => errors.add(name + ': ' + message);
    if (
      variables?.includeDeprecated === true &&
      name !== 'viewPreferenceFieldsForMerge'
    ) {
      fail('Only the display preservation query may request deprecated fields');
    }
    // A single historical migration fixture writes this one unpublished
    // boolean. All other fields, paths and variable shapes stay strict.
    const input = variables?.input;
    if (
      legacy &&
      typeof input?.customersEnabled === 'boolean' &&
      Object.keys(input).length === 1 &&
      !schema.getType('OrganizationUpdateInput').getFields().customersEnabled
    ) {
      exceptions.add('OrganizationUpdateInput.customersEnabled');
      variables = { ...variables, input: {} };
    }
    if (operation.operation === 'mutation') {
      for (const field of Object.keys(variables?.input ?? {}))
        mutationInputs.add(name + '.' + field);
    }
    const defs = operation.variableDefinitions ?? [];
    const result = getVariableValues(schema, defs, variables ?? {});
    for (const error of result.errors ?? []) fail(error.message);
    for (const def of defs)
      checkInput(
        typeFromAST(schema, def.type),
        variables?.[def.variable.name.value],
        fail
      );
  }

  return {
    preferenceFields,
    documents,
    errors,
    operations,
    selections,
    mutationInputs,
    exceptions,
    preserved,
    checkRequest
  };
}

// The typed Go projections also drive the mock fixtures. Check them against
// the independent SDK types, including nullability on related objects.
export function checkCatalog(schema, catalog, errors) {
  for (const [path, columns] of Object.entries(catalog)) {
    const [parent, field] = path.split('.');
    const root = schema.getType(parent)?.getFields()[field];
    if (!root) {
      errors.add('Missing catalog path ' + path);
      continue;
    }
    let row = getNamedType(root.type);
    if (row.name.endsWith('Connection'))
      row = getNamedType(row.getFields().nodes.type);
    for (const {
      field: source,
      kind,
      nonNullValue,
      nonNullParent
    } of columns) {
      const parts = source.split('.');
      const relation =
        parts.length === 2 ? row.getFields()[parts[0]] : undefined;
      const owner = relation ? getNamedType(relation.type) : row;
      const leaf = owner.getFields?.()[parts.at(-1)];
      const label = path + '.' + source;
      if ((parts.length === 2 && !relation) || !leaf) {
        errors.add('Invalid catalog projection ' + label);
        continue;
      }
      if (
        nonNullParent !== Boolean(relation && isNonNullType(relation.type)) ||
        nonNullValue !== isNonNullType(leaf.type)
      ) {
        errors.add('Incorrect catalog nullability ' + label);
      }
      const type = isNonNullType(leaf.type) ? leaf.type.ofType : leaf.type;
      const expected =
        isEnumType(type) ||
        ['ID', 'String', 'DateTime', 'TimelessDate'].includes(type.name)
          ? 'String'
          : String(type);
      if (kind !== expected)
        errors.add(
          'Incorrect catalog type ' + label + ': ' + kind + ' vs ' + expected
        );
    }
  }
}

// Every public top-level input on a managed mutation should have a mapping
// or a documented reason to stay out of Terraform. A new SDK field therefore
// needs a decision even if none of the existing mock configurations use it.
const otherPreferenceTargets = new Set([
  'initiativeLabelId',
  'labelId',
  'projectId',
  'projectLabelId',
  'releasePipelineId',
  'teamId',
  'userId'
]);

export function checkMutationInputs(
  schema,
  operations,
  observed,
  samples,
  errors
) {
  const expected = new Map();
  const mutations = schema.getMutationType().getFields();
  for (const name of operations) {
    const arg = mutations[name]?.args.find((a) => a.name === 'input');
    if (!arg) continue;
    const type = getNamedType(arg.type);
    if (!isInputObjectType(type)) {
      errors.add(name + ' has an unexpected input type');
      continue;
    }
    for (const field of Object.values(type.getFields())) {
      // UUIDs are allocated by Linear. Personal and non-view preference
      // targets have no equivalent workspace read path in this provider.
      if (
        field.name === 'id' &&
        name.endsWith('Create') &&
        !isNonNullType(field.type)
      )
        continue;
      if (
        name === 'viewPreferencesCreate' &&
        otherPreferenceTargets.has(field.name)
      )
        continue;
      if (obsoleteInputs.has(type.name + '.' + field.name)) continue;
      expected.set(name + '.' + field.name, { type, field });
    }
  }

  const covered = new Set();
  for (const key of observed) {
    if (expected.has(key)) covered.add(key);
    else errors.add('Unexpected mutation input ' + key);
  }
  for (const { attribute, operation, field: key, value } of samples) {
    const path = operation + '.' + key;
    const spec = expected.get(path);
    const fail = (message) =>
      errors.add(attribute + ' -> ' + path + ': ' + message);
    if (!spec) {
      fail('No public input mapping');
      continue;
    }
    // A single configurable attribute is changed at a time. Coerce its
    // value independently of required siblings, which are validated in the
    // complete requests. This also covers nested enum and input deprecations.
    const defs = parse(
      'query sample($v: ' + spec.field.type + ') { __typename }'
    ).definitions[0].variableDefinitions;
    const result = getVariableValues(schema, defs, { v: value });
    for (const error of result.errors ?? []) fail(error.message);
    checkInput(spec.type, { [key]: value }, fail);
    covered.add(path);
  }
  for (const path of expected.keys()) {
    if (!covered.has(path)) errors.add('No input fixture for ' + path);
  }
  return covered;
}
