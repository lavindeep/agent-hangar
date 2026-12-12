import { memo, type ReactNode } from "react";

// Display link labels without loading the destinations or rendering HTML.
function inline(text: string) {
  return text.split(/(`[^`\n]+`|\*\*[^*\n]+\*\*|!?\[[^\]\n]{1,256}\]\([^()\n]{1,2048}\))/).map((part, i) => {
    if (i % 2 === 0) return part;
    if (part.startsWith("`")) return <code key={i} className="rounded bg-hover px-1 text-[0.9em]">{part.slice(1, -1)}</code>;
    if (part.startsWith("**")) return <strong key={i}>{part.slice(2, -2)}</strong>;
    const [label, url] = part.slice(part.indexOf("[") + 1, -1).split("](");
    return <span key={i} title={url}>{label}</span>;
  });
}

export const ReadingView = memo(function ReadingView({ content }: { content: string }) {
  const lines = content.split(/\r?\n/);
  const end = lines[0]?.trim() === "---" ? lines.findIndex((line, i) => i > 0 && line.trim() === "---") : -1;
  const blocks: ReactNode[] = [];
  const bullet = /^[-*+]\s+/;
  const numbered = /^\d+\.\s+/;
  for (let i = end + 1; i < lines.length;) {
    const start = i;
    const line = lines[i++]!;
    if (!line.trim()) continue;
    const heading = /^(#{1,6})\s+(.+)/.exec(line);
    if (heading) {
      const Heading = heading[1] === "#" ? "h2" : "h3";
      blocks.push(<Heading key={start} className="mt-6 font-semibold first:mt-0">{inline(heading[2]!)}</Heading>);
    } else if (line.startsWith("```")) {
      while (i < lines.length && lines[i]?.trim() !== "```") i++;
      blocks.push(<pre key={start} className="rounded-md bg-bg p-3 text-sm whitespace-pre-wrap">{lines.slice(start + 1, i).join("\n")}</pre>);
      i++;
    } else if (bullet.test(line) || numbered.test(line)) {
      const ordered = numbered.test(line);
      const marker = ordered ? numbered : bullet;
      while (marker.test(lines[i] ?? "")) i++;
      const items = lines.slice(start, i).map((row, j) => <li key={j}>{inline(row.replace(marker, ""))}</li>);
      blocks.push(ordered
        ? <ol key={start} start={parseInt(line, 10)} className="list-decimal pl-6">{items}</ol>
        : <ul key={start} className="list-disc pl-6">{items}</ul>);
    } else {
      while (lines[i]?.trim() && !/^(?:#{1,6}\s|```|[-*+]\s|\d+\.\s)/.test(lines[i]!)) i++;
      blocks.push(<p key={start} className="whitespace-pre-wrap">{inline(lines.slice(start, i).join("\n"))}</p>);
    }
  }
  return (
    <article className="max-w-[72ch] space-y-3 text-[max(1rem,var(--text-base))] leading-relaxed [&_h2]:text-xl [&_h3]:text-lg [&_li]:my-1 [&_li]:marker:text-faint">
      {blocks.length ? blocks : "No body text. Open Source to see the full file."}
    </article>
  );
});
