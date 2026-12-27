import type { InputHTMLAttributes } from 'react'
import { FieldError, Input, Label, Text, TextField, type TextFieldProps } from 'react-aria-components'

type Props = Omit<TextFieldProps, 'className' | 'children'> & {
  label: string
  hint?: string
  error?: string
  inputProps?: InputHTMLAttributes<HTMLInputElement>
}

export function Field({ label, hint, error, inputProps, ...props }: Props) {
  // A server error must not become the browser's own, which would block the corrected form.
  return (
    <TextField className="field" isInvalid={error ? true : undefined} validationBehavior={error ? 'aria' : undefined} {...props}>
      <Label>{label}</Label>
      <Input {...inputProps} />
      {hint && <Text slot="description">{hint}</Text>}
      {/* Without a server error, the browser's own message shows. */}
      <FieldError>{error || undefined}</FieldError>
    </TextField>
  )
}
