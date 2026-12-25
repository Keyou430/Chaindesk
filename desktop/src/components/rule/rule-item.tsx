import { alpha, Box, Chip, styled, Typography } from '@mui/material'
import { Rule } from 'tauri-plugin-mihomo-api'

const Item = styled(Box)(({ theme }) => ({
  display: 'flex',
  alignItems: 'center',
  padding: '8px 16px',
  color: theme.palette.text.primary,
  transition: 'background-color 0.12s ease',
  '&:hover': {
    backgroundColor: alpha(theme.palette.primary.main, 0.04),
  },
}))

const COLOR = [
  'primary.main',
  'secondary.main',
  'info.main',
  'warning.main',
  'success.main',
]

interface Props {
  value: Rule & { lineNo: number }
}

const parseColor = (text: string) => {
  if (text === 'REJECT' || text === 'REJECT-DROP') return 'error.main'
  if (text === 'DIRECT') return 'text.primary'

  let sum = 0
  for (let i = 0; i < text.length; i++) {
    sum += text.charCodeAt(i)
  }
  return COLOR[sum % COLOR.length]
}

const RuleItem = (props: Props) => {
  const { value } = props
  const typeText =
    typeof value.type === 'string' ? value.type : value.type.Unknown

  return (
    <Item sx={{ borderBottom: '1px solid var(--divider-color)' }}>
      <Typography
        color="text.secondary"
        variant="caption"
        className="omni-mono"
        sx={{
          minWidth: 42,
          mr: 2,
          textAlign: 'right',
          fontWeight: 600,
        }}
      >
        {value.lineNo}
      </Typography>

      <Box sx={{ userSelect: 'text', minWidth: 0, flex: 1 }}>
        <Typography
          component="h6"
          variant="body2"
          color="text.primary"
          className="omni-mono"
          sx={{ fontWeight: 600, mb: 0.4 }}
        >
          {value.payload || '-'}
        </Typography>

        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25 }}>
          <Chip
            size="small"
            variant="outlined"
            className="omni-mono"
            label={typeText}
            sx={{ height: 20, fontSize: 10.5 }}
          />
          <Typography
            component="span"
            variant="caption"
            className="omni-mono"
            color={parseColor(value.proxy)}
            sx={{ fontWeight: 700 }}
          >
            {value.proxy}
          </Typography>
        </Box>
      </Box>
    </Item>
  )
}

export default RuleItem
