import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { firstAgents, savedAgents, saveAgents } from './agents'
import { api } from './api'
import { App } from './App'
import { OrchestratorProvider } from './OrchestratorContext'
import { LayoutProvider } from './LayoutContext'
import './index.css'

const render = () =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <OrchestratorProvider>
        <LayoutProvider>
          <App />
        </LayoutProvider>
      </OrchestratorProvider>
    </StrictMode>,
  )

// A first run has no saved agents, so it asks for them before the first render. The provider reports an error.
if (savedAgents().length > 0) render()
else void firstAgents(api).then(saveAgents, () => {}).then(render)
