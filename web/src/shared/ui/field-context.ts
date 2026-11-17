import { createContext, useContext } from 'react';

/** The id of the control inside the current Field, and the id of that field's label. */
export interface FieldControl {
  id: string;
  labelId: string;
}

export const FieldContext = createContext<FieldControl | null>(null);

export function useFieldControl(): FieldControl | null {
  return useContext(FieldContext);
}
