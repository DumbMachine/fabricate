import { formatTimestamp, richHtml } from "@fabricate/sandbox-ui"
import { Empty } from "./bits.tsx"
import { visibleArticles, type ArticleFilter, type DeskIndex } from "./data.ts"

export function ArticleList({
  index,
  filter,
  query,
  onOpen,
}: {
  index: DeskIndex
  filter: ArticleFilter
  query: string
  onOpen: (id: string) => void
}) {
  const articles = visibleArticles(index, filter, query)
  if (articles.length === 0) {
    return <Empty>{query ? "No articles match this search." : "No articles in this view."}</Empty>
  }
  return (
    <div className="zd-table-wrap">
      <table className="zd-table">
        <thead>
          <tr>
            <th>Title</th>
            <th>Category</th>
            <th>Status</th>
            <th>Author</th>
            <th>Modified Time</th>
          </tr>
        </thead>
        <tbody>
          {articles.map((article) => (
            <tr key={article.id} onClick={() => onOpen(article.id)}>
              <td>
                <button type="button" className="zd-subject" onClick={() => onOpen(article.id)}>
                  {article.title || "Untitled"}
                </button>
                {article.summary ? <p className="zd-summary">{article.summary}</p> : null}
              </td>
              <td>{index.categoryName(article.categoryId)}</td>
              <td>
                <span className={`zd-pill ${(article.status ?? "").toLowerCase() === "published" ? "is-published" : "is-draft"}`}>
                  {article.status || "Draft"}
                </span>
              </td>
              <td>{index.agentName(article.authorId)}</td>
              <td className="zd-time">{formatTimestamp(article.modifiedTime || article.createdTime)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function ArticleDetail({
  index,
  articleId,
  onBack,
}: {
  index: DeskIndex
  articleId: string
  onBack: () => void
}) {
  const article = (index.state.articles ?? []).find((item) => item.id === articleId)
  if (!article) return <Empty>This article is not in the scenario.</Empty>
  return (
    <article className="zd-record zd-article">
      <button type="button" className="zd-back" onClick={onBack}>
        Knowledge Base
      </button>
      <header className="zd-record-head">
        <div>
          <p className="zd-kicker">{index.categoryName(article.categoryId)}</p>
          <h1>{article.title || "Untitled"}</h1>
          <p>
            {article.status || "Draft"} · {index.agentName(article.authorId)} ·{" "}
            {formatTimestamp(article.modifiedTime || article.createdTime)}
          </p>
        </div>
      </header>
      <div className="zd-prose zd-article-body" dangerouslySetInnerHTML={{ __html: richHtml(article.answer || "") }} />
      {article.tags && article.tags.length > 0 ? (
        <div className="zd-tags">
          {article.tags.map((tag) => (
            <span key={tag}>{tag}</span>
          ))}
        </div>
      ) : null}
    </article>
  )
}
