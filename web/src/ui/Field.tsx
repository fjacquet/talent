import type { InputHTMLAttributes } from 'react'
import { FieldError, Input, Label, Text, TextField, type TextFieldProps } from 'react-aria-components'

type Props = Omit<TextFieldProps, 'className' | 'children'> & {
  label: string
  hint?: string
  error?: string
  inputProps?: InputHTMLAttributes<HTMLInputElement>
}

export function Field({ label, hint, error, inputProps, ...props }: Props) {
  return (
    <TextField className="field" isInvalid={error ? true : undefined} {...props}>
      <Label>{label}</Label>
      <Input {...inputProps} />
      {hint && <Text slot="description">{hint}</Text>}
      {/* Without a server error, the browser's own message shows. */}
      <FieldError>{error || undefined}</FieldError>
    </TextField>
  )
}
