export type SignalKind = 'done' | 'blocked' | 'needs-you'

export type Signal = {
  key: string
  repo: string
  branch: string
  kind: SignalKind
  pr: number | null
}

export type Approval = {
  issue: string
  /** What `worktender approve --json` printed, stderr first; shown when there is no preview. */
  output: string
  /** The payload and hash from its JSON document; null when it gave none. */
  shown: { payload: string; sha256: string } | null
  /** Set while Approve runs, so a second press does nothing. */
  pending: boolean
  /** What Approve printed, once pressed. */
  result: string | null
}

export type Summary = {
  working: number
  idle: number
  blocked: number
  done: number
  total: number
}

declare module 'claude-code' {
  interface PluginState {
    'worktender-watch': {
      /** Signal keys already announced, so a reload does not announce them again. */
      seen: string[] | null
      /** Keys the person dismissed from the band. */
      dismissed: string[]
      /** What needs attention now, as of the last poll. */
      attention: Signal[]
      summary: Summary | null
      /** The issue `/wt approve` is showing, while its pane is open. */
      approval: Approval | null
    }
  }
}
