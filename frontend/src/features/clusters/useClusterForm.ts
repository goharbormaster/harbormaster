import { useCallback, useReducer } from "react";
import type { CreateClusterForm } from "@/lib/deploy";

export type ClusterFormAction =
  | { type: "set"; key: keyof CreateClusterForm; value: CreateClusterForm[keyof CreateClusterForm] }
  | { type: "update"; fn: (prev: CreateClusterForm) => CreateClusterForm }
  | { type: "reset"; form: CreateClusterForm };

/**
 * Every create-cluster form transition goes through this reducer, so the
 * state shape and its mutations live in one place instead of a dozen
 * `setForm` closures inside the modal.
 */
export function clusterFormReducer(
  state: CreateClusterForm,
  action: ClusterFormAction,
): CreateClusterForm {
  switch (action.type) {
    case "set":
      return { ...state, [action.key]: action.value };
    case "update":
      return action.fn(state);
    case "reset":
      return action.form;
    default:
      return state;
  }
}

/**
 * Create-cluster form state. `set` is the typed single-field setter, and
 * `update` is the functional escape hatch for multi-field transitions
 * (defaults, blueprint prefill, platform switches).
 */
export function useClusterForm(initial: CreateClusterForm) {
  const [form, dispatch] = useReducer(clusterFormReducer, initial);
  const set = useCallback(
    <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) =>
      dispatch({ type: "set", key, value }),
    [],
  );
  const update = useCallback(
    (fn: (prev: CreateClusterForm) => CreateClusterForm) => dispatch({ type: "update", fn }),
    [],
  );
  const reset = useCallback((next: CreateClusterForm) => dispatch({ type: "reset", form: next }), []);
  return { form, set, update, reset };
}
