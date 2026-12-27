import {
  Baby, BookOpen, Briefcase, Car, Clapperboard, Coins, Dumbbell, Gift, HeartPulse, House, KeyRound, Landmark, PawPrint,
  Phone, PiggyBank, Plane, Receipt, Shield, Shirt, ShoppingBasket, Tag, TrainFront, Utensils, Wrench, Zap, type LucideIcon,
} from 'lucide-react'
import type { components } from '../api/schema'

type Icon = components['schemas']['Icon']
export type Color = components['schemas']['Color']

export const icons: Record<Icon, LucideIcon> = {
  tag: Tag, 'shopping-basket': ShoppingBasket, utensils: Utensils, house: House, 'key-round': KeyRound, zap: Zap,
  'train-front': TrainFront, car: Car, 'heart-pulse': HeartPulse, shield: Shield, clapperboard: Clapperboard,
  plane: Plane, landmark: Landmark, receipt: Receipt, gift: Gift, briefcase: Briefcase, coins: Coins,
  'piggy-bank': PiggyBank, shirt: Shirt, baby: Baby, 'book-open': BookOpen, 'paw-print': PawPrint,
  dumbbell: Dumbbell, wrench: Wrench, phone: Phone,
}

/** The logo, else the icon, else the initial. Decoration: the name is written next to it. */
export function Disc({ logo, icon, color = 'slate', name }: { logo?: string; icon?: Icon; color?: Color; name: string }) {
  if (logo) {
    return (
      <span className="disc logo" aria-hidden="true">
        <img src={logo} alt="" />
      </span>
    )
  }
  const Glyph = icon && icons[icon]
  return (
    <span className={`disc disc-${color}`} aria-hidden="true">
      {Glyph ? <Glyph /> : [...name][0]?.toLocaleUpperCase()}
    </span>
  )
}
