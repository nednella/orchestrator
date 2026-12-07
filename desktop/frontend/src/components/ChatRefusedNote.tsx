type ChatRefusedNoteProps = { command: string }

// ChatRefusedNote follows Claude's refusal of a command that its headless run does not have.
export function ChatRefusedNote({ command }: ChatRefusedNoteProps) {
  return <p className="px-1 pt-3 text-label text-dim">{`Claude runs /${command} only in its own terminal. Open a terminal and run claude there.`}</p>
}
