import { useSearchParams } from 'react-router-dom'

// The tab of a page, in its address, so that going back to the page or sharing
// it keeps the tab. The first tab is the default and leaves the address plain.
export function useTab<T extends string>(tabs: readonly T[]): [T, (next: T) => void] {
  const [params, setParams] = useSearchParams()
  const asked = params.get('tab') as T
  const tab = tabs.includes(asked) ? asked : tabs[0]
  const setTab = (next: T) =>
    setParams(
      (current) => {
        if (next === tabs[0]) current.delete('tab')
        else current.set('tab', next)
        return current
      },
      { replace: true },
    )
  return [tab, setTab]
}
