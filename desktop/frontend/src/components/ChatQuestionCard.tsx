import { Check, ChevronDown, Minus } from 'lucide-react'
import { Fragment, memo, useState } from 'react'
import { isOpened, setOpened } from '../chatOpen'
import { questionsOf } from '../chatQuestions'
import type { Question } from '../chatQuestions'
import { OpenQuestions } from './OpenQuestions'

// id is the question's tool call; request is '' until Claude asks for the approval that answers the questions; answers
// is what they were answered with.
type ChatQuestionCardProps = { thread: string; agentLabel: string; id: string; request: string; input: unknown; answer: 'allow' | 'deny' | undefined; answers: Record<string, string> | null; expired: boolean; result: string | null }

export const ChatQuestionCard = memo(function ChatQuestionCard({ thread, agentLabel, id, request, input, answer, answers, expired, result }: ChatQuestionCardProps) {
  const [open, setOpen] = useState(() => isOpened(thread, id))
  const questions = questionsOf(input)
  if (!answer && !expired && result === null) return <OpenQuestions thread={thread} agentLabel={agentLabel} id={id} request={request} input={input} questions={questions} />
  const toggle = () => {
    setOpened(thread, id, !open)
    setOpen(!open)
  }
  if (answers) return <AnsweredQuestions questions={questions} answers={answers} open={open} onToggle={toggle} />
  const status = answer === 'deny' ? 'Not answered' : expired ? 'The question expired' : 'Answered'
  const Mark = answer === 'deny' || expired ? Minus : Check

  return (
    <div className="chat-card q-done">
      <p className="q-done-head" data-answered={Mark === Check}>
        <Mark aria-hidden="true" />
        {status}
      </p>
      {questions.map((q) => (
        <QuestionTitle key={q.question} question={q} />
      ))}
    </div>
  )
})

type AnsweredQuestionsProps = { questions: Question[]; answers: Record<string, string>; open: boolean; onToggle(): void }

// AnsweredQuestions is one line that names the first answer, and opens to every question's header beside its answer.
function AnsweredQuestions({ questions, answers, open, onToggle }: AnsweredQuestionsProps) {
  const header = (q: Question, i: number) => q.header || `Question ${i + 1}`
  const first = questions[0]

  return (
    <div className="chat-card q-done">
      <button className="q-done-head" data-answered="true" aria-expanded={open} onClick={onToggle}>
        <Check aria-hidden="true" />
        <span className="flex-none">{questions.length === 1 ? 'Answered 1 question' : `Answered ${questions.length} questions`}</span>
        {!open && first && (
          <span className="q-done-first">
            · {header(first, 0)}: {answers[first.question] ?? ''}
          </span>
        )}
        <ChevronDown className="q-done-chevron" aria-hidden="true" />
      </button>
      {open && (
        <dl className="q-answers">
          {questions.map((q, i) => (
            <Fragment key={q.question}>
              <dt>{header(q, i)}</dt>
              <dd className="select-text">{answers[q.question] ?? ''}</dd>
            </Fragment>
          ))}
        </dl>
      )}
    </div>
  )
}

type QuestionTitleProps = { question: Question }

function QuestionTitle({ question }: QuestionTitleProps) {
  return (
    <div className="flex flex-col gap-0.5">
      {question.header && <p className="label">{question.header}</p>}
      <p className="text-body break-words text-soft select-text">{question.question}</p>
    </div>
  )
}
