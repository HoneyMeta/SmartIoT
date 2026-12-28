import type { TSL, Prop } from './tsl'

/** Translate the view only. The editor and exports always use the original names. */
export function modelNames(x: TSL, english: boolean): TSL {
  if (!english) return x
  const name = (v: { name: string; nameEn?: string }) => v.nameEn?.trim() || v.name
  function property(p: Prop): Prop {
    return { ...p, name: name(p), fields: p.fields?.map(property), item: p.item && property(p.item) }
  }
  return {
    properties: x.properties.map(property),
    services: x.services.map(s => ({ ...s, name: name(s), input: s.input?.map(property), output: s.output?.map(property) })),
    events: x.events.map(e => ({ ...e, name: name(e), output: e.output?.map(property) })),
  }
}
