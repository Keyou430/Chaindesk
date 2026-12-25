import { ChevronRightRounded } from '@mui/icons-material'
import {
  Box,
  List,
  ListItem,
  ListItemButton,
  ListItemText,
  ListSubheader,
  Paper,
} from '@mui/material'
import CircularProgress from '@mui/material/CircularProgress'
import { alpha } from '@mui/material/styles'
import React, { ReactNode, useState } from 'react'

import isAsyncFunction from '@/utils/is-async-function'

interface ItemProps {
  label: ReactNode
  extra?: ReactNode
  children?: ReactNode
  secondary?: ReactNode
  onClick?: () => void | Promise<any>
}

export const SettingItem: React.FC<ItemProps> = ({
  label,
  extra,
  children,
  secondary,
  onClick,
}) => {
  const clickable = !!onClick

  const primary = (
    <Box sx={{ display: 'flex', alignItems: 'center', fontSize: '14px' }}>
      <span>{label}</span>
      {extra ? extra : null}
    </Box>
  )

  const [isLoading, setIsLoading] = useState(false)
  const handleClick = () => {
    if (onClick) {
      if (isAsyncFunction(onClick)) {
        setIsLoading(true)
        onClick()!.finally(() => setIsLoading(false))
      } else {
        onClick()
      }
    }
  }

  return clickable ? (
    <ListItem
      disablePadding
      sx={{
        borderTop: '1px solid',
        borderColor: 'divider',
      }}
    >
      <ListItemButton
        onClick={handleClick}
        disabled={isLoading}
        sx={{ px: 2, py: 1.1 }}
      >
        <ListItemText primary={primary} secondary={secondary} />
        {isLoading ? (
          <CircularProgress color="inherit" size={20} />
        ) : (
          <ChevronRightRounded />
        )}
      </ListItemButton>
    </ListItem>
  ) : (
    <ListItem
      sx={{
        px: 2,
        py: 1,
        borderTop: '1px solid',
        borderColor: 'divider',
      }}
    >
      <ListItemText primary={primary} secondary={secondary} />
      {children}
    </ListItem>
  )
}

export const SettingList: React.FC<{
  title: string
  children: ReactNode
}> = ({ title, children }) => (
  <Paper
    elevation={0}
    sx={{
      borderRadius: 2.5,
      border: '1px solid',
      borderColor: 'divider',
      overflow: 'hidden',
    }}
  >
    <List disablePadding>
      <ListSubheader
        sx={(theme) => ({
          px: 2,
          py: 1.15,
          lineHeight: 1.4,
          fontSize: '13.5px',
          fontWeight: 700,
          letterSpacing: '0.02em',
          color: theme.palette.text.primary,
          bgcolor: alpha(theme.palette.background.default, 0.55),
        })}
        disableSticky
      >
        {title}
      </ListSubheader>

      {children}
    </List>
  </Paper>
)
