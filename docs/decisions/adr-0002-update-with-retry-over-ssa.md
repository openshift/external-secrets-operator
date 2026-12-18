# ADR-0002: UpdateWithRetry Over Server-Side Apply

**Status**: Accepted
**Date**: 2025-05-15
**Deciders**: ESO team
**Component**: External Secrets Operator

## Context

The operator must create and update Kubernetes resources for the operand deployment. Two primary patterns exist: Server-Side Apply (SSA) and traditional Update with conflict retry. Some resources (Secret, ConfigMap) have fields managed by external controllers (cert-manager, CNO), requiring careful handling.

## Decision

Use `UpdateWithRetry` (Get → set ResourceVersion → Update) as the primary update pattern. Use `patchResourceMetadata` (JSON Patch) for metadata-only updates on co-managed resources. Use MergePatch for CR annotation tracking.

## Rationale

1. **Simplicity** — `UpdateWithRetry` is straightforward and well-understood within the team
2. **Co-managed resources** — Secrets (Data managed by cert-controller/cert-manager) and ConfigMaps (Data managed by CNO) require metadata-only patches to avoid overwriting externally managed fields
3. **Field-level change detection** — Custom `HasObjectChanged` / `deploymentSpecModified` functions provide precise drift detection without SSA's field ownership complexity

## Consequences

### Positive

- No field ownership conflicts with external controllers
- `ObjectMetadataModified` avoids unnecessary updates to Secrets and ConfigMaps whose Data is externally managed
- Precise change detection via type-specific comparison functions

### Negative

- Must maintain type-switch comparison functions (`HasObjectChanged`) for each resource type
- `createWithFallback` needed to handle AlreadyExists from label-filtered cache misses

### Neutral

- `RetryOnConflict` handles concurrent modification gracefully

## Exceptions

ValidatingAdmissionPolicies and ValidatingAdmissionPolicyBindings are reconciled with a server-side apply patch (`applyClusterObject` in `pkg/controller/external_secrets/validatingadmissionpolicy.go`), not `UpdateWithRetry`.

The operator's RBAC for these two resources is narrowed to the exact policy names it ships, so that a compromised operator cannot install an arbitrary cluster-wide admission policy. The RBAC authorizer only honours `resourceNames` for requests that carry a name in the path, and a `POST` create request does not — so a name-restricted role cannot usefully grant create for a bare create. A named apply patch does carry the name, so every write the operator makes is checked against the name list.

The role still needs the `create` verb: an apply patch against an object that does not exist yet results in a create, and the apiserver runs a second authorization check for that with verb `create`. That check carries the object name, so `resourceNames` constrains it exactly as it constrains the `patch`. The effective grant is `get`, `create`, `patch`, and `delete` on the named policies only.

Because `spec.validationActions` on a binding is `+listType=set`, each action is owned independently under server-side apply. An apply that sets `[Audit]` cannot remove a `Deny` owned by a different field manager — including an earlier `operation: Update` entry from this same operator, since managedFields are keyed by `(manager, operation)`. `ForceOwnership` does not help, as force only resolves conflicts on items the applier actually sets.

The reasons for the general rule do not apply here: these policies are not co-managed (no external controller owns any of their fields), so there is no ownership conflict to avoid, and no typed apply configurations are needed because the apply body is the bindata manifest itself. Change detection still runs first via `HasObjectChanged`, so an up-to-date policy is not rewritten. Apply also subsumes `createWithFallback`: a policy hidden from the label-filtered cache is reconciled back to the desired state by the same call.

This exception is scoped to these two resource types. Do not extend SSA to other operand resources without amending this ADR.

## Alternatives Considered

### Server-Side Apply

**Description**: Use SSA with field managers for all resource updates.
**Rejected because**: Would conflict with cert-manager and CNO field ownership on Secrets and ConfigMaps. SSA's "apply configurations" would require generating typed apply configs for every resource type.

## References

- `pkg/controller/client/client.go` — `UpdateWithRetry` implementation
- `pkg/controller/common/utils.go` — `HasObjectChanged`, `ObjectMetadataModified`, `deploymentSpecModified`
- `pkg/controller/external_secrets/secret.go` — `createWithMetadataFallback` pattern
