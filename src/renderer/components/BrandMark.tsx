import iconUrl from '../assets/youyu-icon.png';

type BrandMarkProps = {
  size?: 'sm' | 'md' | 'lg';
};

export function BrandMark({ size = 'md' }: BrandMarkProps) {
  // Register before React assigns the preloaded src. The bridge filters
  // buffered entries by the identity of the visible image.
  return (
    <img className={`brand-mark brand-mark-${size}`} {...{ elementtiming: 'youyu-main' }} src={iconUrl} alt="YouYu" />
  );
}
