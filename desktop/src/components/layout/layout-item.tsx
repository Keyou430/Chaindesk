import {
  alpha,
  Box,
  ListItem,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Tooltip,
} from '@mui/material'
import type { ReactNode } from 'react'
import { useMatch, useNavigate, useResolvedPath } from 'react-router'

import type { SortableItemRenderProps } from '@/components/base/sortable-item'
import { useVerge } from '@/hooks/use-verge'

interface Props {
  to: string
  children: string
  icon: ReactNode[]
  sortable?: SortableItemRenderProps
}

export const LayoutItem = ({ to, children, icon, sortable }: Props) => {
  const { verge } = useVerge()
  const { menu_icon } = verge ?? {}
  const navCollapsed = verge?.collapse_navbar ?? true
  const resolved = useResolvedPath(to)
  const match = useMatch({ path: resolved.pathname, end: true })
  const navigate = useNavigate()
  const selected = Boolean(match)

  const effectiveMenuIcon =
    navCollapsed && menu_icon === 'disable' ? 'monochrome' : menu_icon

  const buttonNode = (
    <ListItemButton
      ref={sortable?.handleRef}
      selected={selected}
      sx={[
        {
          position: 'relative',
          borderRadius: 2,
          mx: 1,
          px: 1.25,
          py: 0.85,
          cursor: 'pointer',
          transition: 'background-color 0.15s ease, color 0.15s ease',
          '& .MuiListItemText-primary': {
            fontSize: 13,
            fontWeight: selected ? 700 : 500,
            color: selected ? 'text.primary' : 'text.secondary',
          },
        },
        ({ palette: { mode, primary } }) => {
          const bgcolor =
            mode === 'light'
              ? alpha(primary.main, 0.12)
              : alpha(primary.main, 0.16)
          return {
            '&:hover': {
              bgcolor:
                mode === 'light'
                  ? 'rgba(17, 22, 29, 0.04)'
                  : 'rgba(255, 255, 255, 0.04)',
            },
            '&.Mui-selected': { bgcolor },
            '&.Mui-selected:hover': { bgcolor },
          }
        },
      ]}
      aria-label={children}
      onClick={() => void navigate(to)}
    >
      {selected && (
        <Box
          sx={{
            position: 'absolute',
            left: navCollapsed ? 2 : 0,
            top: '22%',
            bottom: '22%',
            width: 3,
            borderRadius: 999,
            bgcolor: 'primary.main',
          }}
        />
      )}

      {(effectiveMenuIcon === 'monochrome' || !effectiveMenuIcon) && (
        <ListItemIcon
          sx={{
            minWidth: 30,
            color: selected ? 'primary.main' : 'text.secondary',
            cursor: 'inherit',
            '& svg': { fontSize: 19 },
          }}
        >
          {icon[0]}
        </ListItemIcon>
      )}
      {effectiveMenuIcon === 'colorful' && (
        <ListItemIcon
          sx={{
            minWidth: 30,
            cursor: 'inherit',
            '& svg': { fontSize: 19 },
          }}
        >
          {icon[1]}
        </ListItemIcon>
      )}
      <ListItemText sx={{ my: 0 }} primary={children} />
    </ListItemButton>
  )

  return (
    <ListItem
      ref={sortable?.ref}
      style={sortable?.style}
      sx={{ py: 0.25, px: 0, maxWidth: 250, mx: 'auto' }}
    >
      {navCollapsed ? (
        <Tooltip title={children} placement="right" arrow>
          {buttonNode}
        </Tooltip>
      ) : (
        buttonNode
      )}
    </ListItem>
  )
}
