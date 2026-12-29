type ChatRefusedNoteProps = { provider: string; agentLabel: string; command: string }

// ChatRefusedNote follows an agent's refusal of a command that its headless run does not have. provider is also the command
// that runs the agent.
export function ChatRefusedNote({ provider, agentLabel, command }: ChatRefusedNoteProps) {
  return <p className="px-1 pt-3 text-label text-dim">{`${agentLabel} runs /${command} only in its own terminal. Open a terminal and run ${provider} there.`}</p>
}
