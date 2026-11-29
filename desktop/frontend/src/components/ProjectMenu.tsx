import { ChevronRight } from 'lucide-react'
import { useOrchestrator } from '../OrchestratorContext'
import { api } from '../api'
import { tileHue, tileStyle } from '../projectTile'
import type { Project } from '../types'
import type { Point } from '../useFloatingAt'
import { ContextMenu } from './ContextMenu'
import { ProjectColorMenu } from './ProjectColorMenu'

type ProjectMenuProps = { project: Project; color: string; at: Point; onPreview(color: string): void; onClose(): void }

export function ProjectMenu({ project, color, at, onPreview, onClose }: ProjectMenuProps) {
  const { projects, switchProject, setUpProject, report } = useOrchestrator('projects', 'switchProject', 'setUpProject', 'report')
  const used = projects.filter((p) => p.key !== project.key).map((p) => p.color)

  const setUp = async () => {
    await switchProject(project.name)
    await setUpProject()
  }

  return (
    <ContextMenu
      label={`Actions for ${project.name}`}
      at={at}
      onClose={onClose}
      items={[
        project.repo !== '' && { label: 'Open on GitHub', run: () => report(() => api.openURL(`https://github.com/${project.repo}`)) },
        { label: 'Set up project', run: () => report(setUp) },
        {
          label: 'Colour',
          separated: true,
          trail: (
            <>
              <span className="project-swatch ml-auto" data-size="small" data-color={color} data-hue={tileHue(color) ?? undefined} style={tileStyle(color)} />
              <ChevronRight size={14} className="text-dim" aria-hidden="true" />
            </>
          ),
          submenu: (props) => <ProjectColorMenu {...props} project={project} used={used} onPreview={onPreview} onPick={(next) => report(() => api.setProjectColor(project.key, next))} />,
        },
      ]}
    />
  )
}
