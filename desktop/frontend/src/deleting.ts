// Deleting is the threads whose delete has started and not ended, by the id the delete was asked for, each with the ids
// of its family: the thread, its descendants and its side chats. Their rows leave the list at once, but what the app
// keeps of them, a draft and a panel, goes only once the delete is done: a refused one brings the rows back.
export type Deleting = Map<string, string[]>

// forgettable is the threads of gone that nothing keeps for a delete that runs.
export function forgettable(gone: string[], deleting: Deleting): string[] {
  const held = new Set([...deleting.values()].flat())
  return gone.filter((id) => !held.has(id))
}

// holdForget holds the threads of the project, side chats too, that no delete holds yet, each as a family of its own,
// since a forget deletes them one by one and tells each with delete:done. It returns the ids it holds, for a refused
// forget to let go of.
export function holdForget(deleting: Deleting, project: string, threads: { id: string; project: string }[]): string[] {
  const held = forgettable(threads.filter((s) => s.project === project).map((s) => s.id), deleting)
  held.forEach((id) => deleting.set(id, [id]))
  return held
}
