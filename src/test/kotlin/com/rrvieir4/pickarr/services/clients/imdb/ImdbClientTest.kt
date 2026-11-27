package com.rrvieir4.pickarr.services.clients.imdb

import com.rrvieir4.pickarr.services.clients.Response
import io.ktor.client.*
import io.ktor.client.engine.cio.*
import io.ktor.client.features.json.*
import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertTrue

class ImdbClientTest {

    private val httpClient = HttpClient(CIO) {
        install(JsonFeature) {
            serializer = GsonSerializer()
        }
    }

    private val imdbClient = ImdbClient(httpClient)

    @Test
    fun `getPopularMovies returns a non-empty list of valid items`() = runBlocking {
        val result = imdbClient.getPopularMovies()

        assertTrue(result is Response.Success, "Expected Success but got: $result")

        val movies = result.body
        assertTrue(movies.isNotEmpty(), "Expected non-empty list of movies")

        movies.forEach { movie ->
            assertTrue(movie.imdbId.startsWith("tt"), "IMDb ID should start with 'tt': ${movie.imdbId}")
            assertTrue(movie.title.isNotBlank(), "Title should not be blank")
            assertTrue(movie.popularityPosition > 0, "Rank should be positive: ${movie.popularityPosition}")
            assertTrue(movie.link.contains(movie.imdbId), "Link should contain IMDb ID")
        }
    }

    @Test
    fun `getPopularTV returns a non-empty list of valid items`() = runBlocking {
        val result = imdbClient.getPopularTV()

        assertTrue(result is Response.Success, "Expected Success but got: $result")

        val shows = result.body
        assertTrue(shows.isNotEmpty(), "Expected non-empty list of TV shows")

        shows.forEach { show ->
            assertTrue(show.imdbId.startsWith("tt"), "IMDb ID should start with 'tt': ${show.imdbId}")
            assertTrue(show.title.isNotBlank(), "Title should not be blank")
            assertTrue(show.popularityPosition > 0, "Rank should be positive: ${show.popularityPosition}")
            assertTrue(show.link.contains(show.imdbId), "Link should contain IMDb ID")
        }
    }
}
