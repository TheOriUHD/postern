import { useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from "react";
import { StyleSheet, TextInput, useWindowDimensions, type TextInputInstance, type TextInputProps } from "react-native";

export type SteadyTextInputProps = TextInputProps & { ref?: Ref<TextInputInstance> };

const ONE_LINE = { lineHeight: undefined };

/**
 * A text field that takes `value` like a controlled `TextInput` but never writes
 * the user's own typing back into the native field.
 *
 * A controlled `TextInput` loses keystrokes: while the screen re-renders on the
 * first edit (the composer turning "dirty"), every character typed in that moment
 * and after it is thrown away. So the native field owns the text, and it is only
 * written to when `value` says something else than what the field holds: cleared
 * after an address became a token, a template put in, a bullet added.
 *
 * Use this instead of `<TextInput value={…}>` everywhere.
 */
export function SteadyTextInput({ ref, value, defaultValue, onChangeText, onSubmitEditing, style, ...props }: SteadyTextInputProps) {
  const input = useRef<TextInputInstance>(null);
  useImperativeHandle(ref, () => input.current as TextInputInstance, []);
  const initial = value ?? defaultValue ?? "";
  // What the native field holds.
  const held = useRef(initial);
  // What React last asked it to hold. Changing this is what writes to the field;
  // `then` is the second half of writing the same string twice in a row.
  const [written, setWritten] = useState<{ text: string; then?: string }>({ text: initial });

  useLayoutEffect(() => {
    if (value === undefined || value === held.current) return;
    const before = held.current;
    held.current = value;
    // Emptying goes through the command alone: a second write through the prop
    // would race the first one and the next keystrokes.
    if (value === "") input.current?.clear();
    else setWritten((w) => (w.text === value ? { text: before, then: value } : { text: value }));
  });

  useLayoutEffect(() => {
    if (written.then !== undefined) setWritten({ text: written.then });
  }, [written]);

  // Return can arrive before the last typed character has been rendered, so the
  // submit handler runs a moment later, as it is by then.
  const submit = useRef(onSubmitEditing);
  useLayoutEffect(() => {
    submit.current = onSubmitEditing;
  });

  // A new colour or text size makes the native field take the written string
  // again, so it has to be what is in the field now, not what was there first.
  const { fontScale } = useWindowDimensions();
  const color = StyleSheet.flatten(style)?.color;
  useLayoutEffect(() => {
    setWritten((w) => (w.text === held.current ? w : { text: held.current }));
  }, [color, fontScale]);

  return (
    <TextInput
      {...props}
      ref={input}
      // On iOS a line height pushes the text of a one-line field below its label.
      style={props.multiline ? style : [style, ONE_LINE]}
      defaultValue={written.text}
      onChangeText={(t) => {
        held.current = t;
        onChangeText?.(t);
      }}
      onSubmitEditing={onSubmitEditing ? (e) => setTimeout(() => submit.current?.(e), 0) : undefined}
    />
  );
}
