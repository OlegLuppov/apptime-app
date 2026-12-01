import Link from "next/link";

/** Links the Apptime brand mark to the home page. */
export function Brand() {
  return (
    <Link className="brand" href="/" aria-label="Apptime — на главную">
      <span className="brand-mark" aria-hidden="true"><span /><span /><span /><span /></span>
      <span>apptime<span className="brand-dot">.</span></span>
    </Link>
  );
}
