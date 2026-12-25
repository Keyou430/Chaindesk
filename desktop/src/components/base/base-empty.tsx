import { alpha, Box, Typography } from '@mui/material'
import { useTheme } from '@mui/material/styles'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import type { TranslationKey } from '@/types/generated/i18n-keys'

interface Props {
  text?: ReactNode
  textKey?: TranslationKey
  extra?: ReactNode
}

export const BaseEmpty = ({
  text,
  textKey = 'shared.statuses.empty',
  extra,
}: Props) => {
  const { t } = useTranslation()
  const theme = useTheme()
  const strokeMain = alpha(theme.palette.text.secondary, 0.36)
  const accentSignal = theme.palette.primary.main

  const resolvedText: ReactNode = text !== undefined ? text : t(textKey)

  return (
    <Box
      sx={({ palette }) => ({
        width: '100%',
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        gap: 1.25,
        color: alpha(palette.text.secondary, 0.78),
      })}
    >
      <svg width="72" height="72" viewBox="0 0 72 72" aria-hidden="true">
        <circle
          cx="36"
          cy="36"
          r="28"
          fill="none"
          stroke={strokeMain}
          strokeWidth="1.25"
          strokeDasharray="4 4"
        />
        <circle
          cx="36"
          cy="36"
          r="17"
          fill="none"
          stroke={strokeMain}
          strokeWidth="1.25"
        />
        <line
          x1="8"
          y1="36"
          x2="64"
          y2="36"
          stroke={strokeMain}
          strokeWidth="1"
        />
        <line
          x1="36"
          y1="8"
          x2="36"
          y2="64"
          stroke={strokeMain}
          strokeWidth="1"
        />
        <path
          d="M36 36 L54 18"
          stroke={alpha(accentSignal, 0.7)}
          strokeWidth="1.75"
          strokeLinecap="round"
        />
        <circle cx="36" cy="36" r="3" fill={accentSignal} fillOpacity="0.8" />
      </svg>
      <Typography sx={{ fontSize: '0.95rem', fontWeight: 600 }}>
        {resolvedText}
      </Typography>
      {extra}
    </Box>
  )
}
