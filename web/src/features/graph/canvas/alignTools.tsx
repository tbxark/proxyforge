import {
  AlignCenterHorizontal, AlignCenterVertical, AlignEndHorizontal, AlignEndVertical, AlignHorizontalDistributeCenter,
  AlignStartHorizontal, AlignStartVertical, AlignVerticalDistributeCenter, Columns3, Rows3,
} from 'lucide-react';
import type { ReactNode } from 'react';
import type { AlignMode } from '@/features/graph/store/graph.ts';

export interface AlignTool {
  mode: AlignMode;
  label: string;
  icon: ReactNode;
  /** Distribution needs three nodes: with two there is nothing to even out. */
  min?: number;
}

/** The layout tools, in groups; shared by the toolbar and the context menu. */
export const ALIGN_GROUPS: AlignTool[][] = [
  [
    { mode: 'left', label: 'Align left', icon: <AlignStartVertical /> },
    { mode: 'centerX', label: 'Center horizontally', icon: <AlignCenterVertical /> },
    { mode: 'right', label: 'Align right', icon: <AlignEndVertical /> },
  ],
  [
    { mode: 'top', label: 'Align top', icon: <AlignStartHorizontal /> },
    { mode: 'centerY', label: 'Center vertically', icon: <AlignCenterHorizontal /> },
    { mode: 'bottom', label: 'Align bottom', icon: <AlignEndHorizontal /> },
  ],
  [
    { mode: 'distributeX', label: 'Distribute horizontally', icon: <AlignHorizontalDistributeCenter />, min: 3 },
    { mode: 'distributeY', label: 'Distribute vertically', icon: <AlignVerticalDistributeCenter />, min: 3 },
  ],
  [
    { mode: 'row', label: 'Compact row', icon: <Columns3 /> },
    { mode: 'column', label: 'Compact column', icon: <Rows3 /> },
  ],
];
