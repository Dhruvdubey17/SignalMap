// Takes a Pressable's props and gives back the same control, pressed in to 0.97 while held,
// or dimmed instead under Reduce Motion.
import { useState, type ReactNode } from "react";
import {
  Pressable,
  type PressableProps,
  type StyleProp,
  type ViewStyle,
} from "react-native";
import Animated, {
  cubicBezier,
  useReducedMotion,
} from "react-native-reanimated";

const EASE_OUT = cubicBezier(0.23, 1, 0.32, 1);

type Props = Omit<PressableProps, "style" | "children"> & {
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
};

export function PressableScale({ style, children, ...rest }: Props) {
  const [pressed, setPressed] = useState(false);
  const reduced = useReducedMotion();
  const feedback = reduced
    ? { opacity: pressed ? 0.6 : 1, transitionProperty: "opacity" as const }
    : {
        transform: [{ scale: pressed ? 0.97 : 1 }],
        transitionProperty: "transform" as const,
      };
  return (
    <Pressable
      {...rest}
      onPressIn={() => setPressed(true)}
      onPressOut={() => setPressed(false)}
    >
      <Animated.View
        style={[
          style,
          feedback,
          { transitionDuration: 120, transitionTimingFunction: EASE_OUT },
          rest.disabled && { opacity: 0.4 },
        ]}
      >
        {children}
      </Animated.View>
    </Pressable>
  );
}
