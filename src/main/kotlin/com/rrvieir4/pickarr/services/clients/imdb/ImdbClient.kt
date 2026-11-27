package com.rrvieir4.pickarr.services.clients.imdb

import com.rrvieir4.pickarr.services.clients.PickarrError
import com.rrvieir4.pickarr.services.clients.Response
import com.rrvieir4.pickarr.services.clients.pickarrPost
import com.rrvieir4.pickarr.services.utils.rewrap
import io.ktor.client.*
import io.ktor.client.request.*
import io.ktor.http.*

class ImdbClient(private val httpClient: HttpClient) {

    suspend fun getPopularMovies(): Response<List<ImdbItem>, PickarrError> {
        return getPopular(CHART_MOST_POPULAR_MOVIES)
    }

    suspend fun getPopularTV(): Response<List<ImdbItem>, PickarrError> {
        return getPopular(CHART_MOST_POPULAR_TV_SHOWS)
    }

    private suspend fun getPopular(chartType: String): Response<List<ImdbItem>, PickarrError> {
        val query = """
            query {
                chartTitles(chart: {chartType: $chartType}, first: $RESULTS_LIMIT) {
                    edges {
                        node {
                            id
                            originalTitleText { text }
                            releaseYear { year }
                            ratingsSummary { aggregateRating voteCount }
                        }
                        currentRank
                    }
                }
            }
        """.trimIndent()

        return httpClient.pickarrPost<ImdbGraphQlResponse>(GRAPHQL_URL, HttpStatusCode.OK) {
            contentType(ContentType.Application.Json)
            header(HEADER_IMDB_CLIENT_NAME, HEADER_IMDB_CLIENT_NAME_VALUE)
            body = mapOf("query" to query)
        }.rewrap { response ->
            val edges = response.data?.chartTitles?.edges
            if (edges != null) {
                Response.Success(edges.map { edge ->
                    val node = edge.node
                    ImdbItem(
                        imdbId = node.id,
                        title = node.originalTitleText.text,
                        year = node.releaseYear?.year ?: 0,
                        link = "$IMDB_URL/title/${node.id}",
                        rating = (node.ratingsSummary.aggregateRating ?: 0.0).toFloat(),
                        totalVotes = node.ratingsSummary.voteCount ?: 0,
                        popularityPosition = edge.currentRank
                    )
                })
            } else {
                Response.Failure(PickarrError.ParseError("Could not parse imdb graphql response"))
            }
        }
    }

    private companion object {
        private const val IMDB_URL = "https://www.imdb.com"
        private const val GRAPHQL_URL = "https://graphql.imdb.com/"
        private const val RESULTS_LIMIT = 100

        private const val CHART_MOST_POPULAR_MOVIES = "MOST_POPULAR_MOVIES"
        private const val CHART_MOST_POPULAR_TV_SHOWS = "MOST_POPULAR_TV_SHOWS"

        // graphql.imdb.com rejects requests without this header with a 403
        private const val HEADER_IMDB_CLIENT_NAME = "x-imdb-client-name"
        private const val HEADER_IMDB_CLIENT_NAME_VALUE = "imdb-web-next-localized"
    }
}
